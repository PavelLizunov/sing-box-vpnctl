//go:build with_connectudp

package connectudp

import (
	"context"
	"encoding/base64"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"github.com/sagernet/quic-go"
	"github.com/sagernet/quic-go/http3"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/common/dialer"
	"github.com/sagernet/sing-box/common/tls"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	qtls "github.com/sagernet/sing-quic"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
)

const pathPrefix = "/.well-known/masque/udp/"

var _ adapter.InterfaceUpdateListener = (*Outbound)(nil)

type Outbound struct {
	outbound.Adapter
	logger        log.ContextLogger
	dialer        N.Dialer
	server        M.Socksaddr
	tlsConfig     tls.Config
	authority     string
	authorization string
	transport     http3.Transport

	mu         sync.Mutex
	scope      context.Context
	generation context.Context
	cancel     context.CancelCauseFunc
}

func RegisterOutbound(registry *outbound.Registry) {
	outbound.Register(registry, option.ConnectUDPType, NewOutbound)
}

func NewOutbound(ctx context.Context, _ adapter.Router, logger log.ContextLogger, tag string, options option.ConnectUDPOutboundOptions) (adapter.Outbound, error) {
	server := options.ServerOptions.Build().Unwrap()
	if !validHost(server) || server.Port == 0 {
		return nil, fmt.Errorf("connect-udp: invalid server or server_port")
	}
	if options.Username == "" || options.Password == "" || strings.Contains(options.Username, ":") ||
		strings.ContainsFunc(options.Username+options.Password, func(r rune) bool { return r < ' ' || r == '\x7f' }) {
		return nil, fmt.Errorf("connect-udp: valid Basic proxy username and password are required")
	}
	if options.TLS == nil || !options.TLS.Enabled {
		return nil, fmt.Errorf("connect-udp: tls.enabled is required")
	}
	name := server.AddrString()
	if options.TLS.ServerName != "" {
		identity := M.ParseSocksaddrHostPort(options.TLS.ServerName, 0).Unwrap()
		if !validHost(identity) {
			return nil, fmt.Errorf("connect-udp: invalid tls.server_name")
		}
		name = identity.AddrString()
	}
	if server.IsDomain() && (options.DomainResolver == nil || options.DomainResolver.Server == "") {
		return nil, fmt.Errorf("connect-udp: domain_resolver is required for a proxy hostname")
	}
	proxyDialer, err := dialer.NewWithOptions(dialer.Options{
		Context:          ctx,
		Options:          options.DialerOptions,
		RemoteIsDomain:   server.IsDomain(),
		ResolverOnDetour: true,
		NewDialer:        true,
	})
	if err != nil {
		return nil, err
	}
	tlsConfig, err := tls.NewSTDClient(ctx, logger, name, option.OutboundTLSOptions{
		Enabled:         true,
		ServerName:      name,
		MinVersion:      "1.3",
		ALPN:            []string{http3.NextProtoH3},
		Certificate:     options.TLS.Certificate,
		CertificatePath: options.TLS.CertificatePath,
	})
	if err != nil {
		return nil, err
	}
	authority := net.JoinHostPort(name, strconv.Itoa(int(server.Port)))
	if server.Port == 443 {
		authority = strings.TrimSuffix(authority, ":443")
	}
	return &Outbound{
		Adapter:       outbound.NewAdapterWithDialerOptions(option.ConnectUDPType, tag, []string{N.NetworkUDP}, options.DialerOptions),
		logger:        logger,
		dialer:        proxyDialer,
		server:        server,
		tlsConfig:     tlsConfig,
		authority:     authority,
		authorization: "Basic " + base64.StdEncoding.EncodeToString([]byte(options.Username+":"+options.Password)),
		transport:     http3.Transport{EnableDatagrams: true, DisableCompression: true, MaxResponseHeaderBytes: 64 << 10},
	}, nil
}

func validHost(address M.Socksaddr) bool {
	if address.IsIP() {
		return address.Addr.Zone() == ""
	}
	return address.IsDomain() && M.IsDomainName(address.Fqdn) && address.Fqdn != "."
}

func (o *Outbound) Start(stage adapter.StartStage, scope *adapter.Scope) error {
	if stage == adapter.StartStateInitialize {
		o.mu.Lock()
		defer o.mu.Unlock()
		if o.cancel == nil {
			o.scope = scope.Context()
			o.generation, o.cancel = context.WithCancelCause(o.scope)
			scope.Add(o.Close)
		}
	}
	return nil
}

func (o *Outbound) Close() error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.cancel != nil {
		o.cancel(net.ErrClosed)
		o.cancel = nil
	}
	return nil
}

func (o *Outbound) InterfaceUpdated(context.Context) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.cancel != nil {
		o.cancel(net.ErrClosed)
		o.generation, o.cancel = context.WithCancelCause(o.scope)
	}
}

func (o *Outbound) DialContext(ctx context.Context, network string, destination M.Socksaddr) (net.Conn, error) {
	if N.NetworkName(network) != N.NetworkUDP {
		return nil, fmt.Errorf("connect-udp: unsupported network %q", network)
	}
	conn, err := o.open(ctx, destination)
	if err != nil {
		return nil, err
	}
	return conn, nil
}

func (o *Outbound) ListenPacket(ctx context.Context, destination M.Socksaddr) (net.PacketConn, error) {
	conn, err := o.open(ctx, destination)
	if err != nil {
		return nil, err
	}
	return conn, nil
}

func (o *Outbound) open(ctx context.Context, destination M.Socksaddr) (*packetConn, error) {
	destination = destination.Unwrap()
	if !validHost(destination) || destination.Port == 0 {
		return nil, fmt.Errorf("connect-udp: invalid destination host or port")
	}
	o.mu.Lock()
	generation := o.generation
	o.mu.Unlock()
	if generation == nil || generation.Err() != nil {
		return nil, net.ErrClosed
	}
	ctx, metadata := adapter.ExtendContext(ctx)
	metadata.Outbound = o.Tag()
	metadata.Destination = destination
	o.logger.InfoContext(ctx, "outbound packet connection to ", destination)

	dialCtx, cancel := context.WithTimeout(ctx, C.TCPTimeout)
	defer cancel()
	stopReset := context.AfterFunc(generation, cancel)
	defer stopReset()
	raw, err := o.dialer.DialContext(dialCtx, N.NetworkUDP, o.server)
	if err != nil {
		return nil, fmt.Errorf("connect-udp: dial proxy: %w", err)
	}
	conn, err := qtls.Dial(dialCtx, raw, o.tlsConfig, &quic.Config{
		EnableDatagrams: true, MaxIncomingStreams: -1,
	})
	if err != nil {
		raw.Close()
		return nil, fmt.Errorf("connect-udp: QUIC handshake: %w", err)
	}
	stream, datagrams, err := o.openStream(dialCtx, conn, destination)
	if err == nil && generation.Err() != nil {
		err = net.ErrClosed
	}
	if err != nil {
		conn.CloseWithError(quic.ApplicationErrorCode(http3.ErrCodeNoError), "")
		raw.Close()
		return nil, err
	}
	return newPacketConn(generation, raw, conn, stream, datagrams, destination), nil
}

func (o *Outbound) openStream(ctx context.Context, conn *quic.Conn, destination M.Socksaddr) (*http3.RequestStream, bool, error) {
	client := o.transport.NewClientConn(conn)
	select {
	case <-ctx.Done():
		return nil, false, ctx.Err()
	case <-client.Context().Done():
		return nil, false, context.Cause(client.Context())
	case <-client.ReceivedSettings():
	}
	if !client.Settings().EnableExtendedConnect {
		return nil, false, fmt.Errorf("connect-udp: proxy did not enable HTTP/3 Extended CONNECT")
	}
	stream, err := client.OpenRequestStream(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("connect-udp: open request stream: %w", err)
	}
	stop := context.AfterFunc(ctx, func() {
		stream.CancelRead(quic.StreamErrorCode(http3.ErrCodeRequestCanceled))
		stream.CancelWrite(quic.StreamErrorCode(http3.ErrCodeRequestCanceled))
	})
	request := &http.Request{
		Method: http.MethodConnect,
		Proto:  option.ConnectUDPType,
		URL:    connectUDPURL(o.authority, destination),
		Header: http.Header{
			http3.CapsuleProtocolHeader: {"?1"},
			"Proxy-Authorization":       {o.authorization},
		},
	}
	err = stream.SendRequestHeader(request)
	var response *http.Response
	if err == nil {
		response, err = readResponse(stream)
	}
	if !stop() || ctx.Err() != nil {
		return nil, false, ctx.Err()
	}
	if err != nil {
		return nil, false, fmt.Errorf("connect-udp: exchange request headers: %w", err)
	}
	if err := validateResponse(response); err != nil {
		return nil, false, err
	}
	datagrams := client.Settings().EnableDatagrams && conn.ConnectionState().SupportsDatagrams.Remote
	return stream, datagrams, nil
}

func readResponse(stream *http3.RequestStream) (*http.Response, error) {
	for range 6 {
		response, err := stream.ReadResponse()
		if err != nil {
			return nil, err
		}
		if response.StatusCode < 100 || response.StatusCode >= 200 || response.StatusCode == http.StatusSwitchingProtocols {
			return response, nil
		}
	}
	return nil, fmt.Errorf("connect-udp: too many informational responses")
}

// Protocol: connectUDPURL follows transport/http/connect_udp.go in SagerNet/sing-box v1.15.0-alpha.16.
func connectUDPURL(authority string, destination M.Socksaddr) *url.URL {
	host := destination.AddrString()
	port := "/" + strconv.Itoa(int(destination.Port)) + "/"
	return &url.URL{
		Scheme:  "https",
		Host:    authority,
		Path:    pathPrefix + host + port,
		RawPath: pathPrefix + strings.ReplaceAll(url.PathEscape(host), ":", "%3A") + port,
	}
}

func validateResponse(response *http.Response) error {
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("connect-udp: proxy returned HTTP %d", response.StatusCode)
	}
	switch response.StatusCode {
	case http.StatusNoContent, http.StatusResetContent, http.StatusPartialContent:
		return fmt.Errorf("connect-udp: invalid capsule response status %d", response.StatusCode)
	}
	for _, header := range []string{"Content-Length", "Content-Type", "Transfer-Encoding"} {
		if len(response.Header.Values(header)) != 0 {
			return fmt.Errorf("connect-udp: invalid capsule response header %s", header)
		}
	}
	return nil
}
