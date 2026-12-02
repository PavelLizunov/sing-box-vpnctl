//go:build with_soar

package include

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"io"
	"net"
	"os"
	"testing"
	"time"

	soarlib "github.com/getlantern/soar"
	"github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json"
	M "github.com/sagernet/sing/common/metadata"

	"github.com/stretchr/testify/require"
)

const testSoarServerKey = "Zq1uXo7UxLo+FvW/2mVyW0lJr9pPTFDJVL82cGyRQ3k="

func TestSoarOutboundRegistered(t *testing.T) {
	registry := OutboundRegistry()
	options, loaded := registry.CreateOptions("soar")
	require.True(t, loaded)
	require.IsType(t, &option.SoarOutboundOptions{}, options)
}

func TestSoarBoxStarts(t *testing.T) {
	ctx := Context(context.Background())
	options, err := json.UnmarshalExtendedContext[option.Options](ctx, []byte(`{"log":{"level":"warn"},"outbounds":[{"type":"soar","tag":"soar-out","zone":"tunnel.test","server_public_key":"`+testSoarServerKey+`","resolvers":["127.0.0.1:5353"],"tcp":"auto","safe_qname":101,"session_idle":"45s","max_streams":32}]}`))
	require.NoError(t, err)
	instance, err := box.New(box.Options{Context: ctx, Options: options})
	require.NoError(t, err)
	t.Cleanup(func() { _ = instance.Close() })
	require.NoError(t, instance.Start())
	outbound, loaded := instance.Outbound().Outbound("soar-out")
	require.True(t, loaded)
	require.Equal(t, "soar", outbound.Type())
	require.Equal(t, []string{"tcp"}, outbound.Network())
}

func TestSoarBoxCloseClosesOutbound(t *testing.T) {
	resolver, echo, publicKey := startSoarLoopback(t)
	ctx := Context(context.Background())
	options, err := json.UnmarshalExtendedContext[option.Options](ctx, []byte(`{"log":{"level":"warn"},"outbounds":[{"type":"soar","tag":"soar-out","zone":"tunnel.test","server_public_key":"`+base64.StdEncoding.EncodeToString(publicKey)+`","resolvers":["`+resolver+`"]}]}`))
	require.NoError(t, err)
	instance, err := box.New(box.Options{Context: ctx, Options: options})
	require.NoError(t, err)
	t.Cleanup(func() { _ = instance.Close() })
	require.NoError(t, instance.Start())
	outbound, loaded := instance.Outbound().Outbound("soar-out")
	require.True(t, loaded)

	conn, err := outbound.DialContext(t.Context(), "tcp", M.ParseSocksaddr(echo))
	require.NoError(t, err)
	require.NoError(t, conn.SetDeadline(time.Now().Add(30*time.Second)))
	_, err = conn.Write([]byte("live"))
	require.NoError(t, err)
	echoed := make([]byte, 4)
	_, err = io.ReadFull(conn, echoed)
	require.NoError(t, err)
	require.Equal(t, []byte("live"), echoed)

	require.NoError(t, instance.Close())
	closed := make(chan error, 1)
	go func() {
		_, err := conn.Read(make([]byte, 1))
		closed <- err
	}()
	select {
	case err := <-closed:
		require.Error(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("Box.Close left the established soar connection open")
	}
	_ = conn.Close()

	dialCtx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	late, err := outbound.DialContext(dialCtx, "tcp", M.ParseSocksaddr(echo))
	if late != nil {
		_ = late.Close()
	}
	require.ErrorIs(t, err, os.ErrClosed)
}

func TestSoarBoxRejectsBadConfiguration(t *testing.T) {
	instance, err := box.New(box.Options{
		Context: Context(context.Background()),
		Options: option.Options{
			Log: &option.LogOptions{Level: "warn"},
			Outbounds: []option.Outbound{{
				Type: "soar",
				Tag:  "soar-out",
				Options: &option.SoarOutboundOptions{
					ServerPublicKey: testSoarServerKey,
					Resolvers:       []string{"127.0.0.1:53"},
				},
			}},
		},
	})
	if err == nil {
		err = instance.Start()
		_ = instance.Close()
	}
	require.ErrorContains(t, err, "missing zone")
}

func TestSoarServerKeyIsBase64(t *testing.T) {
	decoded, err := base64.StdEncoding.DecodeString(testSoarServerKey)
	require.NoError(t, err)
	require.Len(t, decoded, 32)
}

func startSoarLoopback(t *testing.T) (resolver string, echo string, publicKey ed25519.PublicKey) {
	t.Helper()
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	serveCtx, cancel := context.WithCancel(context.Background())
	server, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() {
		cancel()
		_ = server.Close()
	})
	go func() {
		_ = soarlib.Serve(serveCtx, server, soarlib.ServerConfig{
			Zone:       "tunnel.test",
			PrivateKey: privateKey,
			Dial: func(ctx context.Context, network string, address string) (net.Conn, error) {
				var dialer net.Dialer
				return dialer.DialContext(ctx, network, address)
			},
		})
	}()
	resolverConn, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = resolverConn.Close() })
	go func() {
		query := make([]byte, 4096)
		for {
			n, from, err := resolverConn.ReadFrom(query)
			if err != nil {
				return
			}
			payload := append([]byte(nil), query[:n]...)
			go func() {
				upstream, err := net.Dial("udp", server.LocalAddr().String())
				if err != nil {
					return
				}
				defer upstream.Close()
				_ = upstream.SetDeadline(time.Now().Add(10 * time.Second))
				if _, err = upstream.Write(payload); err != nil {
					return
				}
				answer := make([]byte, 4096)
				n, err := upstream.Read(answer)
				if err != nil {
					return
				}
				_, _ = resolverConn.WriteTo(answer[:n], from)
			}()
		}
	}()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				_, _ = io.Copy(conn, conn)
				_ = conn.Close()
			}()
		}
	}()
	return resolverConn.LocalAddr().String(), listener.Addr().String(), publicKey
}
