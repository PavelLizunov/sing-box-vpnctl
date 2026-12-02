//go:build with_soar

package soar

import (
	"context"
	"net"
	"os"
	"sync"

	soarlib "github.com/getlantern/soar"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/common/dialer"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	E "github.com/sagernet/sing/common/exceptions"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
)

var (
	_ adapter.Outbound                = (*Outbound)(nil)
	_ adapter.InterfaceUpdateListener = (*Outbound)(nil)
	_ adapter.Lifecycle               = (*Outbound)(nil)
)

func RegisterOutbound(registry *outbound.Registry) {
	outbound.Register[option.SoarOutboundOptions](registry, Type, NewOutbound)
}

type Outbound struct {
	outbound.Adapter
	dialer N.Dialer
	config soarlib.Config
	logger log.ContextLogger

	access     sync.Mutex
	generation *clientGeneration
	closed     bool
}

type clientGeneration struct {
	ctx    context.Context
	cancel context.CancelCauseFunc
	ready  chan struct{}
	client *soarlib.Client // Set before ready closes.
}

func NewOutbound(ctx context.Context, _ adapter.Router, logger log.ContextLogger, tag string, options option.SoarOutboundOptions) (adapter.Outbound, error) {
	config, err := build(options)
	if err != nil {
		return nil, err
	}
	tunnelDialer, err := dialer.New(ctx, options.DialerOptions, false)
	if err != nil {
		return nil, err
	}
	instance := &Outbound{
		Adapter: outbound.NewAdapterWithDialerOptions(Type, tag, []string{N.NetworkTCP}, options.DialerOptions),
		dialer:  tunnelDialer,
		logger:  logger,
	}
	instance.config = soarlib.Config{
		Zone:      config.zone,
		ServerKey: config.serverKey,
		Resolvers: config.resolvers,
		// Protocol: discovery stays off, so only the configured resolvers are probed and no bundled or system resolver is used.
		Discovery:   soarlib.Discovery{Enabled: false},
		TCP:         config.tcp,
		SafeQName:   config.safeQName,
		MaxQName:    config.maxQName,
		SessionIdle: config.sessionIdle,
		MaxStreams:  config.maxStreams,
		Logger:      newLibraryLogger(logger),
		ListenPacket: func(ctx context.Context, _, _ string) (net.PacketConn, error) {
			return listenResolverPackets(ctx, instance.dialer, config.resolvers, config.tcp)
		},
		DialTCP: func(ctx context.Context, network string, address string) (net.Conn, error) {
			destination := M.ParseSocksaddr(address)
			if !destination.IsValid() {
				return nil, E.New("soar outbound: invalid resolver address ", address)
			}
			return instance.dialer.DialContext(ctx, N.NetworkTCP, destination)
		},
	}
	return instance, nil
}

func (o *Outbound) Start(stage adapter.StartStage, scope *adapter.Scope) error {
	if stage == adapter.StartStateInitialize && scope != nil {
		scope.Add(o.Close)
	}
	return nil
}

func (o *Outbound) DialContext(ctx context.Context, network string, destination M.Socksaddr) (net.Conn, error) {
	if N.NetworkName(network) != N.NetworkTCP {
		return nil, E.New("soar outbound supports TCP only")
	}
	address := destination.String()
	if !destination.IsValid() || len(address) > maxDestinationLength {
		return nil, E.New("soar outbound: destination must be host:port in at most ", maxDestinationLength, " bytes")
	}
	client, err := o.tunnel(ctx)
	if err != nil {
		return nil, err
	}
	conn, err := client.DialContext(ctx, N.NetworkTCP, address)
	if err != nil {
		return nil, E.Cause(err, "dial ", address, " through soar")
	}
	return conn, nil
}

func (o *Outbound) ListenPacket(context.Context, M.Socksaddr) (net.PacketConn, error) {
	return nil, E.New("soar outbound supports TCP only")
}

func (o *Outbound) InterfaceUpdated(context.Context) {
	o.reset(false)
}

func (o *Outbound) Close() error {
	o.reset(true)
	return nil
}

func (o *Outbound) tunnel(ctx context.Context) (*soarlib.Client, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	o.access.Lock()
	if o.closed {
		o.access.Unlock()
		return nil, os.ErrClosed
	}
	generation := o.generation
	if generation == nil {
		startCtx, cancel := context.WithCancelCause(context.Background())
		generation = &clientGeneration{ctx: startCtx, cancel: cancel, ready: make(chan struct{})}
		o.generation = generation
		go o.startClient(generation)
	}
	o.access.Unlock()

	select {
	case <-ctx.Done():
	case <-generation.ctx.Done():
	case <-generation.ready:
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := context.Cause(generation.ctx); err != nil {
		return nil, err
	}
	return generation.client, nil
}

func (o *Outbound) startClient(generation *clientGeneration) {
	config := o.config
	listenPacket := config.ListenPacket
	ctx := generation.ctx
	// Quirk: NewClient passes context.Background to ListenPacket, so this wrapper re-applies the generation context.
	config.ListenPacket = func(_ context.Context, network string, address string) (net.PacketConn, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		conn, err := listenPacket(ctx, network, address)
		if err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			_ = conn.Close()
			return nil, err
		}
		return conn, nil
	}
	client, err := soarlib.NewClient(config)
	o.access.Lock()
	if o.generation != generation {
		o.access.Unlock()
		if client != nil {
			_ = client.Close()
		}
		return
	}
	if err != nil {
		o.generation = nil
		generation.cancel(E.Cause(err, "start soar client"))
		o.access.Unlock()
		return
	}
	generation.client = client
	close(generation.ready)
	o.access.Unlock()
	o.logger.Debug("soar client started with ", len(o.config.Resolvers), " resolvers")
}

func (o *Outbound) reset(closeOutbound bool) {
	o.access.Lock()
	var cause error = context.Canceled
	if closeOutbound {
		o.closed = true
		cause = os.ErrClosed
	}
	generation := o.generation
	o.generation = nil
	var client *soarlib.Client
	if generation != nil {
		generation.cancel(cause)
		client = generation.client
	}
	o.access.Unlock()
	if client != nil {
		_ = client.Close()
	}
}
