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
)

func RegisterOutbound(registry *outbound.Registry) {
	outbound.Register[option.SoarOutboundOptions](registry, Type, NewOutbound)
}

type Outbound struct {
	outbound.Adapter
	dialer N.Dialer
	config soarlib.Config
	logger log.ContextLogger

	createAccess sync.Mutex
	access       sync.Mutex
	client       *soarlib.Client
	closed       bool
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
		// Protocol: resolver discovery stays off, so the only resolver traffic is the explicitly
		// configured list and no bundled or system resolver is ever probed.
		Discovery:   soarlib.Discovery{Enabled: false},
		TCP:         config.tcp,
		SafeQName:   config.safeQName,
		MaxQName:    config.maxQName,
		SessionIdle: config.sessionIdle,
		MaxStreams:  config.maxStreams,
		Logger:      newLibraryLogger(logger),
		ListenPacket: func(ctx context.Context, network string, address string) (net.PacketConn, error) {
			conn, err := instance.dialer.ListenPacket(ctx, config.listenDestination)
			if err != nil {
				return nil, E.Cause(err, "open soar resolver socket")
			}
			return conn, nil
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

func (o *Outbound) DialContext(ctx context.Context, network string, destination M.Socksaddr) (net.Conn, error) {
	if N.NetworkName(network) != N.NetworkTCP {
		return nil, E.New("soar outbound supports TCP only")
	}
	address := destination.String()
	if !destination.IsValid() || len(address) > maxDestinationLength {
		return nil, E.New("soar outbound: destination must be host:port in at most ", maxDestinationLength, " bytes")
	}
	client, err := o.tunnel()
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

func (o *Outbound) tunnel() (*soarlib.Client, error) {
	o.access.Lock()
	client, closed := o.client, o.closed
	o.access.Unlock()
	if closed {
		return nil, os.ErrClosed
	}
	if client != nil {
		return client, nil
	}
	o.createAccess.Lock()
	defer o.createAccess.Unlock()
	o.access.Lock()
	client, closed = o.client, o.closed
	o.access.Unlock()
	if closed {
		return nil, os.ErrClosed
	}
	if client != nil {
		return client, nil
	}
	client, err := soarlib.NewClient(o.config)
	if err != nil {
		return nil, E.Cause(err, "start soar client")
	}
	o.access.Lock()
	if o.closed {
		o.access.Unlock()
		_ = client.Close()
		return nil, os.ErrClosed
	}
	o.client = client
	o.access.Unlock()
	o.logger.Debug("soar client started with ", len(o.config.Resolvers), " resolvers")
	return client, nil
}

func (o *Outbound) reset(closeOutbound bool) {
	o.access.Lock()
	if closeOutbound {
		o.closed = true
	}
	client := o.client
	o.client = nil
	o.access.Unlock()
	if client != nil {
		_ = client.Close()
	}
}
