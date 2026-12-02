//go:build with_soar

package soar

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	soarlib "github.com/getlantern/soar"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json/badoption"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"

	"github.com/stretchr/testify/require"
)

const testZone = "tunnel.test"

type testResolver struct {
	conn    net.PacketConn
	queries atomic.Int64
	peer    atomic.Value
}

func newTestResolver(t *testing.T, upstream net.Addr) *testResolver {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	resolver := &testResolver{conn: conn}
	t.Cleanup(func() { _ = conn.Close() })
	go resolver.serve(upstream)
	return resolver
}

func (r *testResolver) address() string {
	return r.conn.LocalAddr().String()
}

func (r *testResolver) serve(upstream net.Addr) {
	query := make([]byte, 4096)
	for {
		n, from, err := r.conn.ReadFrom(query)
		if err != nil {
			return
		}
		r.queries.Add(1)
		r.peer.Store(from)
		payload := append([]byte(nil), query[:n]...)
		go func() {
			conn, err := net.Dial("udp", upstream.String())
			if err != nil {
				return
			}
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
			if _, err = conn.Write(payload); err != nil {
				return
			}
			answer := make([]byte, 4096)
			n, err := conn.Read(answer)
			if err != nil {
				return
			}
			_, _ = r.conn.WriteTo(answer[:n], from)
		}()
	}
}

func newTestServer(t *testing.T, zone string) (net.Addr, ed25519.PublicKey) {
	t.Helper()
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(func() {
		cancel()
		_ = conn.Close()
	})
	served := make(chan error, 1)
	go func() {
		served <- soarlib.Serve(ctx, conn, soarlib.ServerConfig{
			Zone:       zone,
			PrivateKey: privateKey,
			Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
				var dialer net.Dialer
				return dialer.DialContext(ctx, network, address)
			},
		})
	}()
	t.Cleanup(func() {
		select {
		case err := <-served:
			if err != nil && !errors.Is(err, net.ErrClosed) && !errors.Is(err, context.Canceled) {
				t.Errorf("soar server: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Errorf("soar server did not stop")
		}
	})
	return conn.LocalAddr(), publicKey
}

func newTestEcho(t *testing.T) (string, <-chan error) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	closed := make(chan error, 8)
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				_, err := io.Copy(conn, conn)
				_ = conn.Close()
				closed <- err
			}()
		}
	}()
	return listener.Addr().String(), closed
}

func soarOptions(t *testing.T, resolver string, publicKey ed25519.PublicKey, zone string) option.SoarOutboundOptions {
	t.Helper()
	return option.SoarOutboundOptions{
		Zone:            zone,
		ServerPublicKey: base64.StdEncoding.EncodeToString(publicKey),
		Resolvers:       []string{resolver},
	}
}

func newTestOutbound(t *testing.T, options option.SoarOutboundOptions) *Outbound {
	t.Helper()
	created, err := NewOutbound(context.Background(), nil, log.NewNOPFactory().Logger(), "soar-out", options)
	require.NoError(t, err)
	outbound := created.(*Outbound)
	t.Cleanup(func() { _ = outbound.Close() })
	return outbound
}

func TestSoarExchangesDataThroughExplicitResolver(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	serverAddress, publicKey := newTestServer(t, testZone)
	resolver := newTestResolver(t, serverAddress)
	echoAddress, closed := newTestEcho(t)
	outbound := newTestOutbound(t, soarOptions(t, resolver.address(), publicKey, testZone))

	conn, err := outbound.DialContext(ctx, "tcp", M.ParseSocksaddr(echoAddress))
	require.NoError(t, err)
	require.NoError(t, conn.SetDeadline(time.Now().Add(30*time.Second)))

	request := []byte("GET / HTTP/1.1\r\nHost: tunnel.test\r\n\r\n")
	_, err = conn.Write(request)
	require.NoError(t, err)
	response := make([]byte, len(request))
	_, err = io.ReadFull(conn, response)
	require.NoError(t, err)
	require.Equal(t, request, response)

	other, err := outbound.DialContext(ctx, "tcp", M.ParseSocksaddr(echoAddress))
	require.NoError(t, err)
	require.NoError(t, other.SetDeadline(time.Now().Add(30*time.Second)))
	_, err = other.Write([]byte("second stream"))
	require.NoError(t, err)
	echo := make([]byte, len("second stream"))
	_, err = io.ReadFull(other, echo)
	require.NoError(t, err)
	require.Equal(t, []byte("second stream"), echo)
	require.NoError(t, other.Close())

	require.NoError(t, conn.Close())
	select {
	case err := <-closed:
		require.NoError(t, err)
	case <-time.After(30 * time.Second):
		t.Fatal("the tunnel server did not close the relayed connection")
	}

	require.Positive(t, resolver.queries.Load(), "the resolver carried no query")
	peer, loaded := resolver.peer.Load().(*net.UDPAddr)
	require.True(t, loaded)
	require.True(t, peer.IP.IsLoopback(), "resolver saw a client outside loopback: %v", peer)

	outbound.access.Lock()
	generation := outbound.generation
	outbound.access.Unlock()
	require.NotNil(t, generation)
	client := generation.client
	require.NotNil(t, client)
	stats := client.PathStats()
	require.Len(t, stats, 1, "the client opened a path the configuration did not name")
	require.Equal(t, resolver.address(), stats[0].Resolver)
	require.False(t, stats[0].Candidate)
	require.True(t, client.Established())
}

func TestSoarExchangesBulkData(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 120*time.Second)
	defer cancel()
	serverAddress, publicKey := newTestServer(t, testZone)
	resolver := newTestResolver(t, serverAddress)
	echoAddress, _ := newTestEcho(t)
	outbound := newTestOutbound(t, soarOptions(t, resolver.address(), publicKey, testZone))

	conn, err := outbound.DialContext(ctx, "tcp", M.ParseSocksaddr(echoAddress))
	require.NoError(t, err)
	defer conn.Close()
	require.NoError(t, conn.SetDeadline(time.Now().Add(90*time.Second)))

	payload := make([]byte, 64<<10)
	_, err = rand.Read(payload)
	require.NoError(t, err)
	written := make(chan error, 1)
	go func() {
		for offset := 0; offset < len(payload); offset += 1024 {
			if _, err := conn.Write(payload[offset : offset+1024]); err != nil {
				written <- err
				return
			}
		}
		written <- nil
	}()
	echoed := make([]byte, len(payload))
	_, err = io.ReadFull(conn, echoed)
	require.NoError(t, err)
	require.NoError(t, <-written)
	require.Equal(t, payload, echoed)
	require.Greater(t, resolver.queries.Load(), int64(100))
}

func TestSoarRejectsUntrustedServer(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	serverAddress, _ := newTestServer(t, testZone)
	otherKey, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	resolver := newTestResolver(t, serverAddress)
	outbound := newTestOutbound(t, soarOptions(t, resolver.address(), otherKey, testZone))

	dialCtx, dialCancel := context.WithTimeout(ctx, 4*time.Second)
	defer dialCancel()
	conn, err := outbound.DialContext(dialCtx, "tcp", M.ParseSocksaddr("127.0.0.1:80"))
	if conn != nil {
		_ = conn.Close()
	}
	require.Error(t, err)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Positive(t, resolver.queries.Load(), "the client never reached the configured resolver")
}

func TestSoarRejectsForeignZone(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	serverAddress, publicKey := newTestServer(t, testZone)
	resolver := newTestResolver(t, serverAddress)
	outbound := newTestOutbound(t, soarOptions(t, resolver.address(), publicKey, "other.test"))

	dialCtx, dialCancel := context.WithTimeout(ctx, 4*time.Second)
	defer dialCancel()
	conn, err := outbound.DialContext(dialCtx, "tcp", M.ParseSocksaddr("127.0.0.1:80"))
	if conn != nil {
		_ = conn.Close()
	}
	require.Error(t, err)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Positive(t, resolver.queries.Load(), "the client never reached the configured resolver")
}

func TestSoarReportsRefusedDestination(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	serverAddress, publicKey := newTestServer(t, testZone)
	resolver := newTestResolver(t, serverAddress)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	refused := listener.Addr().String()
	require.NoError(t, listener.Close())
	outbound := newTestOutbound(t, soarOptions(t, resolver.address(), publicKey, testZone))

	conn, err := outbound.DialContext(ctx, "tcp", M.ParseSocksaddr(refused))
	require.NoError(t, err)
	defer conn.Close()
	require.NoError(t, conn.SetDeadline(time.Now().Add(30*time.Second)))
	_, err = conn.Read(make([]byte, 1))
	require.ErrorIs(t, err, soarlib.ErrStreamReset)
}

func TestSoarLifecycle(t *testing.T) {
	serverAddress, publicKey := newTestServer(t, testZone)
	resolver := newTestResolver(t, serverAddress)
	echoAddress, _ := newTestEcho(t)
	outbound := newTestOutbound(t, soarOptions(t, resolver.address(), publicKey, testZone))

	_, err := outbound.DialContext(t.Context(), "udp", M.ParseSocksaddr(echoAddress))
	require.Error(t, err)
	_, err = outbound.ListenPacket(t.Context(), M.ParseSocksaddr(echoAddress))
	require.Error(t, err)

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	conn, err := outbound.DialContext(ctx, "tcp", M.ParseSocksaddr(echoAddress))
	require.NoError(t, err)
	require.NoError(t, conn.Close())

	outbound.InterfaceUpdated(t.Context())
	conn, err = outbound.DialContext(ctx, "tcp", M.ParseSocksaddr(echoAddress))
	require.NoError(t, err)
	_, err = conn.Write([]byte("after reset"))
	require.NoError(t, err)
	echo := make([]byte, len("after reset"))
	require.NoError(t, conn.SetDeadline(time.Now().Add(30*time.Second)))
	_, err = io.ReadFull(conn, echo)
	require.NoError(t, err)
	require.Equal(t, []byte("after reset"), echo)
	require.NoError(t, conn.Close())

	require.NoError(t, outbound.Close())
	_, err = outbound.DialContext(ctx, "tcp", M.ParseSocksaddr(echoAddress))
	require.Error(t, err)
	require.NoError(t, outbound.Close())
}

type blockedPacketDialer struct {
	N.Dialer
	started chan context.Context
	release chan struct{}
	closed  chan struct{}
	calls   atomic.Int32
}

func blockFirstPacketListen(t *testing.T, outbound *Outbound) (*blockedPacketDialer, func()) {
	t.Helper()
	dialer := &blockedPacketDialer{
		Dialer:  outbound.dialer,
		started: make(chan context.Context, 1),
		release: make(chan struct{}),
		closed:  make(chan struct{}),
	}
	outbound.dialer = dialer
	release := sync.OnceFunc(func() { close(dialer.release) })
	t.Cleanup(release)
	return dialer, release
}

func (d *blockedPacketDialer) ListenPacket(ctx context.Context, destination M.Socksaddr) (net.PacketConn, error) {
	if d.calls.Add(1) != 1 {
		return d.Dialer.ListenPacket(ctx, destination)
	}
	d.started <- ctx
	<-d.release
	// Quirk: model a detour that opens the socket anyway after cancellation.
	conn, err := d.Dialer.ListenPacket(context.WithoutCancel(ctx), destination)
	if err != nil {
		return nil, err
	}
	return &trackedPacketConn{PacketConn: conn, closed: sync.OnceFunc(func() { close(d.closed) })}, nil
}

type trackedPacketConn struct {
	net.PacketConn
	closed func()
}

func (c *trackedPacketConn) Close() error {
	err := c.PacketConn.Close()
	c.closed()
	return err
}

type waitingContext struct {
	context.Context
	onWait func()
}

func (c waitingContext) Done() <-chan struct{} {
	c.onWait()
	return c.Context.Done()
}

type dialResult struct {
	conn net.Conn
	err  error
}

func startTestDial(outbound *Outbound, ctx context.Context, address string) <-chan dialResult {
	done := make(chan dialResult, 1)
	go func() {
		conn, err := outbound.DialContext(ctx, "tcp", M.ParseSocksaddr(address))
		done <- dialResult{conn: conn, err: err}
	}()
	return done
}

func waitForSoarTest[T any](t *testing.T, event <-chan T) T {
	t.Helper()
	select {
	case value := <-event:
		return value
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for Soar lifecycle event")
		var zero T
		return zero
	}
}

func TestSoarConcurrentStartupCallerCancellation(t *testing.T) {
	serverAddress, publicKey := newTestServer(t, testZone)
	resolver := newTestResolver(t, serverAddress)
	echoAddress, _ := newTestEcho(t)
	outbound := newTestOutbound(t, soarOptions(t, resolver.address(), publicKey, testZone))
	dialer, release := blockFirstPacketListen(t, outbound)

	impatient, cancelImpatient := context.WithCancel(t.Context())
	defer cancelImpatient()
	first := startTestDial(outbound, impatient, echoAddress)
	listenCtx := waitForSoarTest(t, dialer.started)

	patient, cancelPatient := context.WithCancel(t.Context())
	defer cancelPatient()
	waiting := make(chan struct{})
	second := startTestDial(outbound, waitingContext{patient, sync.OnceFunc(func() { close(waiting) })}, echoAddress)
	waitForSoarTest(t, waiting)

	cancelImpatient()
	result := waitForSoarTest(t, first)
	require.ErrorIs(t, result.err, context.Canceled)
	require.Nil(t, result.conn)
	require.NoError(t, listenCtx.Err())
	release()

	result = waitForSoarTest(t, second)
	require.NoError(t, result.err)
	conn := result.conn
	defer conn.Close()
	cancelPatient()
	require.NoError(t, listenCtx.Err())
	require.NoError(t, conn.SetDeadline(time.Now().Add(10*time.Second)))
	payload := []byte("retained stream")
	_, err := conn.Write(payload)
	require.NoError(t, err)
	echo := make([]byte, len(payload))
	_, err = io.ReadFull(conn, echo)
	require.NoError(t, err)
	require.Equal(t, payload, echo)

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	other, err := outbound.DialContext(ctx, "tcp", M.ParseSocksaddr(echoAddress))
	require.NoError(t, err)
	require.NoError(t, other.Close())
	require.Equal(t, int32(1), dialer.calls.Load())
}

func TestSoarResetDuringStartup(t *testing.T) {
	for _, test := range []struct {
		name        string
		stop        func(*Outbound, *testing.T)
		dialErr     error
		nextErr     error
		listenCalls int32
	}{
		{
			name:        "close",
			stop:        func(o *Outbound, t *testing.T) { require.NoError(t, o.Close()) },
			dialErr:     os.ErrClosed,
			nextErr:     os.ErrClosed,
			listenCalls: 1,
		},
		{
			name:        "interface update",
			stop:        func(o *Outbound, t *testing.T) { o.InterfaceUpdated(t.Context()) },
			dialErr:     context.Canceled,
			listenCalls: 2,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			publicKey, _, err := ed25519.GenerateKey(rand.Reader)
			require.NoError(t, err)
			outbound := newTestOutbound(t, soarOptions(t, "127.0.0.1:53", publicKey, testZone))
			dialer, release := blockFirstPacketListen(t, outbound)
			const destination = "127.0.0.1:80"
			first := startTestDial(outbound, t.Context(), destination)
			listenCtx := waitForSoarTest(t, dialer.started)

			test.stop(outbound, t)
			require.ErrorIs(t, listenCtx.Err(), context.Canceled)
			result := waitForSoarTest(t, first)
			require.ErrorIs(t, result.err, test.dialErr)
			require.Nil(t, result.conn)

			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			replacement, err := outbound.tunnel(ctx)
			require.ErrorIs(t, err, test.nextErr)
			if test.nextErr == nil {
				require.NotNil(t, replacement)
			}

			release()
			waitForSoarTest(t, dialer.closed)
			retained, err := outbound.tunnel(ctx)
			require.ErrorIs(t, err, test.nextErr)
			require.True(t, retained == replacement, "late socket changed the current generation")
			require.Equal(t, test.listenCalls, dialer.calls.Load())
		})
	}
}

func TestSoarRejectsInvalidOptions(t *testing.T) {
	publicKey, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	valid := func() option.SoarOutboundOptions {
		return option.SoarOutboundOptions{
			Zone:            testZone,
			ServerPublicKey: base64.StdEncoding.EncodeToString(publicKey),
			Resolvers:       []string{"127.0.0.1:53"},
		}
	}
	for name, testCase := range map[string]struct {
		mutate  func(*option.SoarOutboundOptions)
		message string
	}{
		"missing zone":     {func(o *option.SoarOutboundOptions) { o.Zone = "" }, "missing zone"},
		"non ascii zone":   {func(o *option.SoarOutboundOptions) { o.Zone = "tunn\u00e9l.test" }, "printable ASCII"},
		"empty zone label": {func(o *option.SoarOutboundOptions) { o.Zone = "tunnel..test" }, "zone labels"},
		"long zone label":  {func(o *option.SoarOutboundOptions) { o.Zone = repeat("a", 64) + ".test" }, "zone labels"},
		"zone too long":    {func(o *option.SoarOutboundOptions) { o.Zone = repeat("abcdefghij.", 6) + "test" }, "too long to carry the handshake"},
		"zone long with short max": {func(o *option.SoarOutboundOptions) {
			o.Zone = "aabbccddeeffgghhiij"
			o.MaxQName = 60
		}, "in a 60-character query name"},
		"missing key":         {func(o *option.SoarOutboundOptions) { o.ServerPublicKey = "" }, "missing server_public_key"},
		"not base64 key":      {func(o *option.SoarOutboundOptions) { o.ServerPublicKey = "not base64!" }, "standard base64"},
		"short key":           {func(o *option.SoarOutboundOptions) { o.ServerPublicKey = "AAAA" }, "32-byte Ed25519 public key"},
		"missing resolvers":   {func(o *option.SoarOutboundOptions) { o.Resolvers = nil }, "resolvers is empty"},
		"blank resolvers":     {func(o *option.SoarOutboundOptions) { o.Resolvers = []string{" "} }, "resolvers is empty"},
		"named resolver":      {func(o *option.SoarOutboundOptions) { o.Resolvers = []string{"dns.example.com:53"} }, "must be an IP literal"},
		"zero resolver port":  {func(o *option.SoarOutboundOptions) { o.Resolvers = []string{"127.0.0.1:0"} }, "has port 0"},
		"wildcard resolver":   {func(o *option.SoarOutboundOptions) { o.Resolvers = []string{"0.0.0.0:53"} }, "unspecified address"},
		"unknown tcp mode":    {func(o *option.SoarOutboundOptions) { o.TCP = "sometimes" }, "tcp must be"},
		"negative name":       {func(o *option.SoarOutboundOptions) { o.SafeQName = -1 }, "must not be negative"},
		"name above the cap":  {func(o *option.SoarOutboundOptions) { o.MaxQName = 300 }, "must not exceed 253"},
		"safe above max name": {func(o *option.SoarOutboundOptions) { o.SafeQName = 200; o.MaxQName = 101 }, "must not exceed max_qname"},
		"short session idle":  {func(o *option.SoarOutboundOptions) { o.SessionIdle = badoption.Duration(time.Second) }, "session_idle"},
		"too many streams":    {func(o *option.SoarOutboundOptions) { o.MaxStreams = 4096 }, "max_streams"},
	} {
		t.Run(name, func(t *testing.T) {
			options := valid()
			testCase.mutate(&options)
			created, err := NewOutbound(context.Background(), nil, log.NewNOPFactory().Logger(), "soar-out", options)
			if created != nil {
				_ = created.(*Outbound).Close()
			}
			require.Error(t, err)
			require.Contains(t, err.Error(), testCase.message)
		})
	}
}

func TestSoarAcceptsDefaults(t *testing.T) {
	publicKey, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	outbound := newTestOutbound(t, option.SoarOutboundOptions{
		Zone:            "tunnel.test.",
		ServerPublicKey: base64.StdEncoding.EncodeToString(publicKey) + "\n",
		Resolvers:       []string{" 127.0.0.1 ", "127.0.0.1:53", "::1"},
	})
	require.Equal(t, []string{"127.0.0.1:53", "[::1]:53"}, outbound.config.Resolvers)
	require.Equal(t, "tunnel.test", outbound.config.Zone)
	require.Equal(t, "auto", outbound.config.TCP)
	require.Equal(t, defaultSafeQName, outbound.config.SafeQName)
	require.Equal(t, maxNameLength, outbound.config.MaxQName)
	require.False(t, outbound.config.Discovery.Enabled)
	require.Nil(t, outbound.config.Discovery.Cache)
	require.NotNil(t, outbound.config.ListenPacket)
}

func TestSoarNormalizesQNameLimits(t *testing.T) {
	publicKey, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	for name, testCase := range map[string]struct {
		safeQName int
		maxQName  int
		zone      string
		wantSafe  int
		wantMax   int
	}{
		"defaults":            {zone: testZone, wantSafe: 101, wantMax: 253},
		"explicit below max":  {safeQName: 120, maxQName: 200, zone: testZone, wantSafe: 120, wantMax: 200},
		"max caps long safe":  {safeQName: 300, zone: testZone, wantSafe: 253, wantMax: 253},
		"max caps short zone": {maxQName: 60, zone: "t.io", wantSafe: 60, wantMax: 60},
	} {
		t.Run(name, func(t *testing.T) {
			created, err := NewOutbound(context.Background(), nil, log.NewNOPFactory().Logger(), "soar-out", option.SoarOutboundOptions{
				Zone:            testCase.zone,
				ServerPublicKey: base64.StdEncoding.EncodeToString(publicKey),
				Resolvers:       []string{"127.0.0.1:53"},
				SafeQName:       testCase.safeQName,
				MaxQName:        testCase.maxQName,
			})
			require.NoError(t, err)
			outbound := created.(*Outbound)
			t.Cleanup(func() { _ = outbound.Close() })
			require.Equal(t, testCase.wantSafe, outbound.config.SafeQName)
			require.Equal(t, testCase.wantMax, outbound.config.MaxQName)
		})
	}
}

func TestSoarLibraryLogsReachTheCoreLogger(t *testing.T) {
	var buffer bytes.Buffer
	factory := log.NewDefaultFactory(t.Context(), log.Formatter{BaseTime: time.Now(), DisableColors: true}, &buffer, "", nil, false)
	require.NoError(t, factory.Start())
	t.Cleanup(func() { _ = factory.Close() })
	factory.SetLevel(log.LevelDebug)
	handler := newLibraryLogger(factory.Logger())
	handler.With("resolver", "127.0.0.1:53").Warn("send failed", "err", "network is unreachable")
	handler.Debug("path suspended")
	output := buffer.String()
	require.Contains(t, output, "send failed")
	require.Contains(t, output, "resolver=127.0.0.1:53")
	require.Contains(t, output, "network is unreachable")
	require.Contains(t, output, "path suspended")
	require.NotContains(t, output, testZone)
}

func repeat(value string, count int) string {
	out := make([]byte, 0, len(value)*count)
	for i := 0; i < count; i++ {
		out = append(out, value...)
	}
	return string(out)
}
