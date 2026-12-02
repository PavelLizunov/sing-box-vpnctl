//go:build with_connectudp

package connectudp

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/sagernet/quic-go/http3"
	"github.com/sagernet/quic-go/quicvarint"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"

	"github.com/stretchr/testify/require"
)

const (
	testProxyName  = "proxy.invalid"
	testTargetName = "udp-echo.invalid"
	testBasicAuth  = "Basic dXNlcjpwYXNzd29yZA=="
)

func TestConnectUDP(t *testing.T) {
	for _, mode := range []struct {
		name      string
		datagrams bool
	}{
		{"datagrams", true},
		{"capsules", false},
	} {
		t.Run(mode.name, func(t *testing.T) {
			echo := udpEcho(t)
			target := M.ParseSocksaddrHostPort(testTargetName, uint16(echo.Port))
			options := startProxy(t, mode.datagrams, func(w http.ResponseWriter, r *http.Request) {
				port := strconv.Itoa(echo.Port)
				if r.Method != http.MethodConnect || r.Proto != "connect-udp" || r.ProtoMajor != 3 ||
					r.Host != net.JoinHostPort(testProxyName, strconv.Itoa(r.Context().Value(http.LocalAddrContextKey).(*net.UDPAddr).Port)) ||
					r.URL.Scheme != "https" || r.URL.EscapedPath() != "/.well-known/masque/udp/"+testTargetName+"/"+port+"/" ||
					r.Header.Get("Capsule-Protocol") != "?1" || r.Header.Get("Authorization") != "" {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				if r.Header.Get("Proxy-Authorization") != testBasicAuth {
					w.Header().Set("Proxy-Authenticate", `Basic realm="loopback"`)
					w.WriteHeader(http.StatusProxyAuthRequired)
					return
				}
				w.WriteHeader(http.StatusEarlyHints)
				relayEcho(w, r, echo, mode.datagrams)
			})
			out := startOutbound(t, options)
			require.Equal(t, []string{N.NetworkUDP}, out.Network())
			conn, err := out.DialContext(t.Context(), N.NetworkTCP, target)
			require.ErrorContains(t, err, "unsupported network")
			require.Nil(t, conn)

			dialCtx, cancel := context.WithCancel(t.Context())
			packets, err := out.ListenPacket(dialCtx, target)
			cancel()
			require.NoError(t, err)
			t.Cleanup(func() { packets.Close() })
			_, err = packets.WriteTo([]byte("wrong target"), M.ParseSocksaddr("127.0.0.1:1"))
			require.ErrorContains(t, err, "differs from the tunnel target")
			for _, payload := range [][]byte{[]byte("first"), make([]byte, 0), bytes.Repeat([]byte{0x29}, 1100)} {
				checkEcho(t, packets, target, payload)
			}
			if !mode.datagrams {
				checkEcho(t, packets, target, bytes.Repeat([]byte{0x93}, 16000))
			}
			require.NoError(t, packets.SetReadDeadline(time.Now().Add(10*time.Millisecond)))
			_, _, err = packets.ReadFrom(make([]byte, 64))
			require.ErrorIs(t, err, os.ErrDeadlineExceeded)
			require.NoError(t, packets.SetReadDeadline(time.Time{}))

			out.InterfaceUpdated(t.Context())
			_, _, err = packets.ReadFrom(make([]byte, 64))
			require.ErrorIs(t, err, net.ErrClosed)
			conn, err = out.DialContext(t.Context(), N.NetworkUDP, target)
			require.NoError(t, err)
			require.NoError(t, conn.SetReadDeadline(time.Now().Add(3*time.Second)))
			_, err = conn.Write([]byte("after reset"))
			require.NoError(t, err)
			buf := make([]byte, 64)
			n, err := conn.Read(buf)
			require.NoError(t, err)
			require.Equal(t, "after reset", string(buf[:n]))

			require.NoError(t, out.Close())
			_, err = conn.Read(buf)
			require.ErrorIs(t, err, net.ErrClosed)
			out.InterfaceUpdated(t.Context())
			_, err = out.DialContext(t.Context(), N.NetworkUDP, target)
			require.ErrorIs(t, err, net.ErrClosed)
		})
	}
}

func TestConnectUDPRejectsProxyAndTLSFailures(t *testing.T) {
	options := startProxy(t, true, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Proxy-Authorization") != testBasicAuth {
			w.WriteHeader(http.StatusProxyAuthRequired)
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusOK)
		w.(http3.HTTPStreamer).HTTPStream().Close()
	})
	target := M.ParseSocksaddr("127.0.0.1:1234")
	for _, tc := range []struct {
		name    string
		change  func(*option.ConnectUDPOutboundOptions)
		wantErr string
	}{
		{"authentication", func(o *option.ConnectUDPOutboundOptions) { o.Password = "wrong" }, "HTTP 407"},
		{"malformed response", func(o *option.ConnectUDPOutboundOptions) {}, "invalid capsule response header Content-Type"},
		{"untrusted certificate", func(o *option.ConnectUDPOutboundOptions) { o.TLS.Certificate = nil }, "unknown authority"},
		{"wrong name", func(o *option.ConnectUDPOutboundOptions) { o.TLS.ServerName = "wrong.invalid" }, "wrong.invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			options := options
			config := *options.TLS
			options.TLS = &config
			tc.change(&options)
			conn, err := startOutbound(t, options).ListenPacket(t.Context(), target)
			require.ErrorContains(t, err, tc.wantErr)
			require.Nil(t, conn)
		})
	}
}

func TestConnectUDPResetDuringHandshake(t *testing.T) {
	request := make(chan struct{})
	options := startProxy(t, true, func(_ http.ResponseWriter, r *http.Request) {
		close(request)
		<-r.Context().Done()
	})
	out := startOutbound(t, options)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := out.ListenPacket(ctx, M.ParseSocksaddr("127.0.0.1:1234"))
		done <- err
	}()
	select {
	case <-request:
	case <-ctx.Done():
		t.Fatal("the proxy did not receive the Extended CONNECT request")
	}
	out.InterfaceUpdated(t.Context())
	select {
	case err := <-done:
		require.ErrorIs(t, err, context.Canceled)
	case <-ctx.Done():
		t.Fatal("reset did not interrupt the pending request")
	}
}

func TestConnectUDPIPv6Path(t *testing.T) {
	url := connectUDPURL("proxy.invalid:443", M.ParseSocksaddr("[2001:db8::42]:53"))
	require.Equal(t, "/.well-known/masque/udp/2001%3Adb8%3A%3A42/53/", url.RequestURI())
}

func startOutbound(t *testing.T, options option.ConnectUDPOutboundOptions) *Outbound {
	t.Helper()
	logger := log.NewNOPFactory().Logger()
	out, err := NewOutbound(t.Context(), nil, logger, "loopback", options)
	require.NoError(t, err)
	scope := adapter.NewScope(t.Context(), logger)
	t.Cleanup(func() { require.NoError(t, scope.Close()) })
	require.NoError(t, scope.Start("connect-udp", out.(adapter.Lifecycle), adapter.StartStateInitialize))
	return out.(*Outbound)
}

func startProxy(t *testing.T, datagrams bool, handler http.HandlerFunc) option.ConnectUDPOutboundOptions {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	cert := &x509.Certificate{
		SerialNumber: big.NewInt(1), DNSNames: []string{testProxyName},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, key.Public(), key)
	require.NoError(t, err)
	socket, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	require.NoError(t, err)
	server := &http3.Server{
		TLSConfig: &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}},
		Handler:   handler, EnableDatagrams: datagrams,
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = server.Serve(socket)
	}()
	t.Cleanup(func() {
		server.Close()
		socket.Close()
		<-done
	})
	return option.ConnectUDPOutboundOptions{
		ServerOptions: option.ServerOptions{Server: "127.0.0.1", ServerPort: uint16(socket.LocalAddr().(*net.UDPAddr).Port)},
		Username:      "user", Password: "password",
		TLS: &option.ConnectUDPTLSOptions{
			Enabled: true, ServerName: testProxyName,
			Certificate: []string{string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))},
		},
	}
}

func udpEcho(t *testing.T) *net.UDPAddr {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })
	go func() {
		b := make([]byte, 64<<10)
		for {
			n, addr, err := conn.ReadFromUDP(b)
			if err != nil {
				return
			}
			if _, err := conn.WriteToUDP(b[:n], addr); err != nil {
				return
			}
		}
	}()
	return conn.LocalAddr().(*net.UDPAddr)
}

func relayEcho(w http.ResponseWriter, r *http.Request, echo *net.UDPAddr, datagrams bool) {
	udp, err := net.DialUDP("udp4", nil, echo)
	if err != nil {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	defer udp.Close()
	w.Header().Set("Capsule-Protocol", "?1")
	w.WriteHeader(http.StatusOK)
	stream := w.(http3.HTTPStreamer).HTTPStream()
	defer stream.Close()
	parser := http3.NewCapsuleParser(stream)
	reply := make([]byte, 64<<10)
	for {
		var packet []byte
		if datagrams {
			packet, err = stream.ReceiveDatagram(r.Context())
		} else {
			var capsule http3.CapsuleReader
			var kind http3.CapsuleType
			kind, capsule, err = parser.Next()
			if err == nil && kind == 0 {
				packet, err = io.ReadAll(capsule)
			}
		}
		if err != nil || len(packet) == 0 || packet[0] != 0 {
			return
		}
		udp.SetDeadline(time.Now().Add(2 * time.Second))
		if _, err = udp.Write(packet[1:]); err != nil {
			return
		}
		n, err := udp.Read(reply[1:])
		if err != nil {
			return
		}
		if datagrams {
			if err := stream.SendDatagram([]byte{1, 2, 3}); err != nil {
				return
			}
			err = stream.SendDatagram(reply[:n+1])
		} else {
			writer := quicvarint.NewWriter(stream)
			if err := http3.WriteCapsule(writer, 0xface, []byte("ignored capsule")); err != nil {
				return
			}
			err = http3.WriteCapsule(writer, 0, reply[:n+1])
		}
		if err != nil {
			return
		}
	}
}

func checkEcho(t *testing.T, conn net.PacketConn, target M.Socksaddr, payload []byte) {
	t.Helper()
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(3*time.Second)))
	n, err := conn.WriteTo(payload, target)
	require.NoError(t, err)
	require.Equal(t, len(payload), n)
	b := make([]byte, len(payload)+1)
	n, from, err := conn.ReadFrom(b)
	require.NoError(t, err)
	require.Equal(t, target, from)
	require.Equal(t, len(payload), n)
	require.True(t, bytes.Equal(payload, b[:n]), "echo payload differs")
}
