package dnstt

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miekg/dns"
	"github.com/net2share/vaydns/noise"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/outbound"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	sshout "github.com/sagernet/sing-box/protocol/ssh"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
	"github.com/sagernet/sing/service"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"
)

func TestOutboundValidation(t *testing.T) {
	options := option.DNSTTOutboundOptions{
		ServerOptions: option.ServerOptions{Server: "127.0.0.1"},
		FallbackResolvers: []option.ServerOptions{
			{Server: "127.0.0.2"},
			{Server: "::1", ServerPort: 5353},
		},
		Domain:    "tunnel.example.net.",
		PublicKey: strings.Repeat("01", 32),
	}
	logger := log.NewNOPFactory().Logger()
	valid, err := NewOutbound(t.Context(), nil, logger, "dnstt", options)
	require.NoError(t, err)
	o := valid.(*Outbound)
	t.Cleanup(func() { o.Close() })
	require.Equal(t, []M.Socksaddr{
		M.ParseSocksaddr("127.0.0.1:53"),
		M.ParseSocksaddr("127.0.0.2:53"),
		M.ParseSocksaddr("[::1]:5353"),
	}, o.resolvers)
	require.Equal(t, []string{"tcp"}, o.Network())
	_, err = o.ListenPacket(t.Context(), M.Socksaddr{})
	require.ErrorContains(t, err, "only supports TCP")
	_, err = o.DialContext(t.Context(), "udp", M.Socksaddr{})
	require.ErrorContains(t, err, "only supports TCP")

	for _, field := range []string{"server", "fallback_resolvers[0].server", "domain", "public_key"} {
		t.Run(field, func(t *testing.T) {
			invalid := options
			switch field {
			case "server":
				invalid.Server = ""
			case "fallback_resolvers[0].server":
				invalid.FallbackResolvers = []option.ServerOptions{{ServerPort: 53}}
			case "domain":
				invalid.Domain = "."
			case "public_key":
				invalid.PublicKey = "invalid"
			}
			_, err := NewOutbound(t.Context(), nil, logger, "dnstt", invalid)
			require.ErrorContains(t, err, field)
		})
	}
}

func TestOriginalServerSSHDetour(t *testing.T) {
	serverBinary := originalServerBinary(t)
	payload := make([]byte, 64*1024)
	_, err := rand.Read(payload)
	require.NoError(t, err)
	destination := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write(payload)
	}))
	t.Cleanup(destination.Close)
	sshAddr, hostKey := startSSHServer(t, destination.Listener.Addr().String())
	resolver, publicKey := startOriginalServer(t, serverBinary, sshAddr)

	registry := outbound.NewRegistry()
	RegisterOutbound(registry)
	sshout.RegisterOutbound(registry)
	manager := outbound.NewManager(registry, nil, "ssh")
	ctx := service.ContextWith[adapter.OutboundManager](service.ContextWithDefaultRegistry(t.Context()), manager)
	logger := log.NewNOPFactory().Logger()
	require.NoError(t, manager.Create(ctx, nil, logger, "tunnel", Type, &option.DNSTTOutboundOptions{
		ServerOptions: option.ServerOptions{Server: "127.0.0.1", ServerPort: resolver},
		Domain:        "tunnel.test",
		PublicKey:     publicKey,
	}))
	tunnel, found := manager.Outbound("tunnel")
	require.True(t, found)
	t.Cleanup(func() { tunnel.(*Outbound).Close() })
	require.NoError(t, manager.Create(ctx, nil, logger, "ssh", C.TypeSSH, &option.SSHOutboundOptions{
		DialerOptions: option.DialerOptions{Detour: "tunnel"},
		ServerOptions: option.ServerOptions{Server: "192.0.2.1", ServerPort: 22},
		User:          "dnstt-test",
		HostKey:       []string{hostKey},
	}))
	sshOutbound := manager.Default()
	client := destination.Client()
	transport := client.Transport.(*http.Transport)
	transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		return sshOutbound.DialContext(ctx, network, M.ParseSocksaddr(addr))
	}
	client.Timeout = 20 * time.Second
	t.Cleanup(client.CloseIdleConnections)

	for _, reconnect := range []bool{false, true} {
		if reconnect {
			client.CloseIdleConnections()
			sshOutbound.(adapter.IdleConnectionKeeper).CloseIdleConnections()
			tunnel.(adapter.InterfaceUpdateListener).InterfaceUpdated(ctx)
		}
		response, err := client.Get(destination.URL)
		require.NoError(t, err)
		data, err := io.ReadAll(response.Body)
		response.Body.Close()
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, response.StatusCode)
		require.True(t, bytes.Equal(payload, data), "payload changed in transit")
	}
}

func TestOriginalServerResolverFailover(t *testing.T) {
	serverBinary := originalServerBinary(t)
	const payload = "response from DNSTT backend"
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, payload)
	}))
	t.Cleanup(backend.Close)

	for _, test := range []struct {
		name             string
		primaryAvailable bool
	}{
		{name: "primary silent at startup"},
		{name: "established path goes silent", primaryAvailable: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			port, publicKey := startOriginalServer(t, serverBinary, backend.Listener.Addr().String())
			backup := M.ParseSocksaddrHostPort("127.0.0.1", port)
			t.Parallel()
			primary, forwarding := startResolver(t, backup, test.primaryAvailable)
			outside, err := net.ListenPacket("udp4", "127.0.0.1:0")
			require.NoError(t, err)
			t.Cleanup(func() { outside.Close() })
			outsideAddress := M.SocksaddrFromNet(outside.LocalAddr())
			created, err := NewOutbound(t.Context(), nil, log.NewNOPFactory().Logger(), "tunnel", option.DNSTTOutboundOptions{
				ServerOptions:     option.ServerOptions{Server: primary.AddrString(), ServerPort: primary.Port},
				FallbackResolvers: []option.ServerOptions{{Server: backup.AddrString(), ServerPort: backup.Port}},
				Domain:            "tunnel.test",
				PublicKey:         publicKey,
			})
			require.NoError(t, err)
			tunnel := created.(*Outbound)
			t.Cleanup(func() { tunnel.Close() })
			dialer := &recordingDialer{Dialer: tunnel.dialer}
			tunnel.dialer = dialer

			client := &http.Client{
				Timeout: 20 * time.Second,
				Transport: &http.Transport{
					DisableKeepAlives: true,
					DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
						return tunnel.DialContext(ctx, network, outsideAddress)
					},
				},
			}
			request := func() error {
				response, err := client.Get(backend.URL)
				if err != nil {
					return err
				}
				defer response.Body.Close()
				data, err := io.ReadAll(response.Body)
				if err != nil {
					return err
				}
				if response.StatusCode != http.StatusOK || string(data) != payload {
					return fmt.Errorf("unexpected response: %s %q", response.Status, data)
				}
				return nil
			}

			wantDials := []M.Socksaddr{primary}
			if test.primaryAvailable {
				require.NoError(t, request())
				require.Equal(t, wantDials, dialer.destinations())
				active, err := tunnel.getSession(t.Context())
				require.NoError(t, err)
				forwarding.Store(false)
				select {
				case <-active.CloseChan():
				case <-time.After(35 * time.Second):
					t.Fatal("DNSTT session stayed open after the resolver stopped answering")
				}
				wantDials = append(wantDials, primary)
			} else {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				dialErr := make(chan error, 1)
				go func() {
					conn, err := tunnel.DialContext(ctx, "tcp", outsideAddress)
					if conn != nil {
						conn.Close()
					}
					dialErr <- err
				}()
				require.Eventually(t, func() bool {
					return len(dialer.destinations()) > 0
				}, 3*time.Second, 10*time.Millisecond)
				cancel()
				select {
				case err := <-dialErr:
					require.ErrorIs(t, err, context.Canceled)
				case <-time.After(time.Second):
					t.Fatal("DNSTT dial did not return after caller cancellation")
				}
				require.Equal(t, wantDials, dialer.destinations())
			}
			var requests sync.WaitGroup
			results := make([]error, 3)
			for i := range results {
				requests.Go(func() { results[i] = request() })
			}
			requests.Wait()
			for _, err := range results {
				require.NoError(t, err)
			}
			require.Equal(t, append(wantDials, backup), dialer.destinations())
			require.NoError(t, outside.SetReadDeadline(time.Now().Add(50*time.Millisecond)))
			_, _, err = outside.ReadFrom(make([]byte, 1))
			require.ErrorIs(t, err, os.ErrDeadlineExceeded)
		})
	}
}

type recordingDialer struct {
	N.Dialer
	mu    sync.Mutex
	dials []M.Socksaddr
}

func (d *recordingDialer) DialContext(ctx context.Context, network string, destination M.Socksaddr) (net.Conn, error) {
	d.mu.Lock()
	d.dials = append(d.dials, destination)
	d.mu.Unlock()
	return d.Dialer.DialContext(ctx, network, destination)
}

func (d *recordingDialer) destinations() []M.Socksaddr {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]M.Socksaddr(nil), d.dials...)
}

func startResolver(t *testing.T, upstream M.Socksaddr, enabled bool) (M.Socksaddr, *atomic.Bool) {
	t.Helper()
	packetConn, err := net.ListenPacket("udp4", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { packetConn.Close() })
	var forwarding atomic.Bool
	forwarding.Store(enabled)
	client := &dns.Client{Timeout: 2 * time.Second}
	started := make(chan struct{})
	server := &dns.Server{
		PacketConn:        packetConn,
		NotifyStartedFunc: func() { close(started) },
		Handler: dns.HandlerFunc(func(w dns.ResponseWriter, query *dns.Msg) {
			if forwarding.Load() {
				if response, _, err := client.Exchange(query, upstream.String()); err == nil {
					w.WriteMsg(response)
				}
			}
		}),
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.ActivateAndServe() }()
	select {
	case <-started:
	case err := <-serveErr:
		t.Fatalf("start loopback resolver: %v", err)
	}
	t.Cleanup(func() { server.Shutdown() })
	return M.SocksaddrFromNet(packetConn.LocalAddr()), &forwarding
}

func originalServerBinary(t *testing.T) string {
	t.Helper()
	serverBinary := os.Getenv("DNSTT_SERVER")
	if serverBinary == "" {
		t.Skip("set DNSTT_SERVER to the original dnstt-server binary")
	}
	return serverBinary
}

func startOriginalServer(t *testing.T, binary, backend string) (uint16, string) {
	t.Helper()
	reserved, err := net.ListenPacket("udp4", "127.0.0.1:0")
	require.NoError(t, err)
	address := reserved.LocalAddr().(*net.UDPAddr)
	require.NoError(t, reserved.Close())
	key, err := noise.GeneratePrivkey()
	require.NoError(t, err)
	keyPath := filepath.Join(t.TempDir(), "server.key")
	require.NoError(t, os.WriteFile(keyPath, []byte(noise.EncodeKey(key)), 0o600))
	var serverLog bytes.Buffer
	server := exec.CommandContext(t.Context(), binary, "-udp", address.String(), "-privkey-file", keyPath, "tunnel.test", backend)
	server.Stderr = &serverLog
	require.NoError(t, server.Start())
	t.Cleanup(func() {
		server.Process.Kill()
		server.Wait()
		if t.Failed() {
			t.Log(serverLog.String())
		}
	})
	query := new(dns.Msg).SetQuestion(".", dns.TypeTXT)
	probe := dns.Client{Timeout: 100 * time.Millisecond}
	require.Eventually(t, func() bool {
		_, _, err := probe.Exchange(query, address.String())
		return err == nil
	}, 3*time.Second, 50*time.Millisecond, "dnstt-server did not answer a DNS probe")
	return uint16(address.Port), noise.EncodeKey(noise.PubkeyFromPrivkey(key))
}

func startSSHServer(t *testing.T, destination string) (string, string) {
	t.Helper()
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	signer, err := ssh.NewSignerFromKey(privateKey)
	require.NoError(t, err)
	config := &ssh.ServerConfig{NoClientAuth: true}
	config.AddHostKey(signer)
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go acceptSSH(conn, config, destination)
		}
	}()
	return listener.Addr().String(), strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey())))
}

func acceptSSH(conn net.Conn, config *ssh.ServerConfig, destination string) {
	defer conn.Close()
	_, channels, requests, err := ssh.NewServerConn(conn, config)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(requests)
	for request := range channels {
		var target struct {
			Host       string
			Port       uint32
			OriginHost string
			OriginPort uint32
		}
		if request.ChannelType() != "direct-tcpip" || ssh.Unmarshal(request.ExtraData(), &target) != nil || net.JoinHostPort(target.Host, fmt.Sprint(target.Port)) != destination {
			request.Reject(ssh.Prohibited, "unexpected destination")
			continue
		}
		go func() {
			upstream, err := net.DialTimeout("tcp", destination, 3*time.Second)
			if err != nil {
				request.Reject(ssh.ConnectionFailed, err.Error())
				return
			}
			defer upstream.Close()
			channel, requests, err := request.Accept()
			if err != nil {
				return
			}
			defer channel.Close()
			go ssh.DiscardRequests(requests)
			go io.Copy(upstream, channel)
			io.Copy(channel, upstream)
		}()
	}
}
