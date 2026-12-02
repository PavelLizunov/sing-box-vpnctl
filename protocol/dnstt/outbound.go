package dnstt

import (
	"context"
	"net"
	"os"
	"sync"
	"time"

	"github.com/net2share/vaydns/client"
	"github.com/net2share/vaydns/dns"
	"github.com/net2share/vaydns/noise"
	"github.com/net2share/vaydns/turbotunnel"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/common/dialer"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	E "github.com/sagernet/sing/common/exceptions"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
	"github.com/xtaci/smux"
)

var (
	_ adapter.InterfaceUpdateListener = (*Outbound)(nil)
	_ adapter.Lifecycle               = (*Outbound)(nil)
)

const (
	Type                = "dnstt"
	sessionSetupTimeout = 30 * time.Second
)

var wireConfig = turbotunnel.WireConfig{ClientIDSize: 8, Compat: true}

func RegisterOutbound(registry *outbound.Registry) {
	outbound.Register[option.DNSTTOutboundOptions](registry, Type, NewOutbound)
}

type Outbound struct {
	outbound.Adapter
	ctx       context.Context
	dialer    N.Dialer
	resolvers []M.Socksaddr
	domain    dns.Name
	publicKey []byte
	mtu       int

	access  sync.Mutex
	closed  bool
	session *smux.Session
	pending *sessionAttempt
}

type sessionAttempt struct {
	done    chan struct{}
	cancel  context.CancelFunc
	session *smux.Session
	err     error
}

func NewOutbound(ctx context.Context, _ adapter.Router, _ log.ContextLogger, tag string, options option.DNSTTOutboundOptions) (adapter.Outbound, error) {
	resolver := resolverAddress(options.ServerOptions)
	if !resolver.IsValid() {
		return nil, E.New("missing DNSTT resolver server")
	}
	resolvers := []M.Socksaddr{resolver}
	remoteIsDomain := resolver.IsDomain()
	for i, fallback := range options.FallbackResolvers {
		resolver := resolverAddress(fallback)
		if !resolver.IsValid() {
			return nil, E.New("missing DNSTT fallback_resolvers[", i, "].server")
		}
		resolvers = append(resolvers, resolver)
		remoteIsDomain = remoteIsDomain || resolver.IsDomain()
	}
	domain, err := dns.ParseName(options.Domain)
	if err != nil {
		return nil, E.Cause(err, "invalid DNSTT domain")
	}
	if len(domain) == 0 {
		return nil, E.New("missing DNSTT domain")
	}
	mtu := client.DNSNameCapacity(domain, 253, 0) - wireConfig.DataOverhead()
	if mtu < 50 {
		return nil, E.New("DNSTT domain is too long to carry KCP packets")
	}
	publicKey, err := noise.DecodeKey(options.PublicKey)
	if err != nil {
		return nil, E.Cause(err, "invalid DNSTT public_key")
	}
	resolverDialer, err := dialer.New(ctx, options.DialerOptions, remoteIsDomain)
	if err != nil {
		return nil, err
	}
	return &Outbound{
		Adapter:   outbound.NewAdapterWithDialerOptions(Type, tag, []string{N.NetworkTCP}, options.DialerOptions),
		ctx:       ctx,
		dialer:    resolverDialer,
		resolvers: resolvers,
		domain:    domain,
		publicKey: publicKey,
		mtu:       mtu,
	}, nil
}

func resolverAddress(options option.ServerOptions) M.Socksaddr {
	resolver := options.Build()
	if resolver.Port == 0 {
		resolver.Port = 53
	}
	return resolver
}

func (o *Outbound) Start(stage adapter.StartStage, scope *adapter.Scope) error {
	if stage == adapter.StartStateInitialize && scope != nil {
		scope.Add(o.Close)
	}
	return nil
}

func (o *Outbound) DialContext(ctx context.Context, network string, _ M.Socksaddr) (net.Conn, error) {
	if N.NetworkName(network) != N.NetworkTCP {
		return nil, E.New("DNSTT only supports TCP")
	}
	if len(o.resolvers) > 1 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, sessionSetupTimeout)
		defer cancel()
	}
	for retry := false; ; retry = true {
		session, err := o.getSession(ctx)
		if err != nil {
			return nil, err
		}
		stream, err := openStream(ctx, session)
		if err == nil || retry || len(o.resolvers) == 1 || ctx.Err() != nil {
			return stream, err
		}
	}
}

func openStream(ctx context.Context, session *smux.Session) (net.Conn, error) {
	type result struct {
		stream *smux.Stream
		err    error
	}
	opened := make(chan result)
	go func() {
		stream, err := session.OpenStream()
		if err != nil {
			session.Close()
		}
		select {
		case opened <- result{stream, err}:
		case <-ctx.Done():
			if stream != nil {
				stream.Close()
			}
		}
	}()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case result := <-opened:
		if result.err != nil {
			return nil, E.Cause(result.err, "open DNSTT stream")
		}
		return result.stream, nil
	}
}

func (o *Outbound) ListenPacket(context.Context, M.Socksaddr) (net.PacketConn, error) {
	return nil, E.New("DNSTT only supports TCP")
}

func (o *Outbound) getSession(ctx context.Context) (*smux.Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	o.access.Lock()
	if o.closed {
		o.access.Unlock()
		return nil, os.ErrClosed
	}
	if session := o.session; session != nil && !session.IsClosed() {
		o.access.Unlock()
		return session, nil
	}
	attempt := o.pending
	if attempt == nil {
		setupCtx, cancel := context.WithTimeout(o.ctx, sessionSetupTimeout)
		attempt = &sessionAttempt{done: make(chan struct{}), cancel: cancel}
		o.pending = attempt
		go o.startSession(setupCtx, attempt)
	}
	o.access.Unlock()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-attempt.done:
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return attempt.session, attempt.err
	}
}

func (o *Outbound) startSession(ctx context.Context, attempt *sessionAttempt) {
	defer attempt.cancel()
	session, err := o.connectSession(ctx)
	o.access.Lock()
	if o.pending == attempt {
		o.pending = nil
		o.session = session
		attempt.session, attempt.err = session, err
		close(attempt.done)
		o.access.Unlock()
		return
	}
	o.access.Unlock()
	if session != nil {
		session.Close()
	}
	attempt.err = context.Canceled
	close(attempt.done)
}

func (o *Outbound) InterfaceUpdated(context.Context) {
	o.reset(false)
}

func (o *Outbound) Close() error {
	o.reset(true)
	return nil
}

func (o *Outbound) reset(closeOutbound bool) {
	o.access.Lock()
	if closeOutbound {
		o.closed = true
	}
	session, attempt := o.session, o.pending
	o.session, o.pending = nil, nil
	if attempt != nil {
		attempt.cancel()
	}
	o.access.Unlock()
	if session != nil {
		session.Close()
	}
}
