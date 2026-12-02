//go:build with_soar

package soar

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	soarlib "github.com/getlantern/soar"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"

	"github.com/stretchr/testify/require"
)

func TestSoarResolverPacketsNormalizeMappedIPv4(t *testing.T) {
	resolvers, err := buildResolvers([]string{"[::ffff:127.0.0.1]:53", "127.0.0.1"})
	require.NoError(t, err)
	require.Equal(t, []string{"127.0.0.1:53"}, resolvers)
	_, err = buildResolvers([]string{"[::ffff:0.0.0.0]:53"})
	require.ErrorContains(t, err, "unspecified address")
}

func TestSoarResolverPacketsMixedFamilies(t *testing.T) {
	four := newResolverPacketPeer(t, "udp4", "127.0.0.1:0")
	six := newResolverPacketPeer(t, "udp6", "[::1]:0")
	for _, test := range []struct {
		name  string
		peers []net.PacketConn
	}{
		{"IPv4 first", []net.PacketConn{four, six}},
		{"IPv6 first", []net.PacketConn{six, four}},
	} {
		t.Run(test.name, func(t *testing.T) {
			options := soarOptions(t, test.peers[0].LocalAddr().String(), make(ed25519.PublicKey, ed25519.PublicKeySize), testZone)
			options.Resolvers = append(options.Resolvers, test.peers[1].LocalAddr().String())
			outbound := newTestOutbound(t, options)
			conn, err := outbound.config.ListenPacket(t.Context(), "udp", ":0")
			require.NoError(t, err)
			defer conn.Close()
			exchangeResolverPackets(t, conn, test.peers...)
		})
	}
}

func TestSoarResolverPacketsUseDestinationBoundSockets(t *testing.T) {
	first := newResolverPacketPeer(t, "udp4", "127.0.0.1:0")
	second := newResolverPacketPeer(t, "udp4", "127.0.0.1:0")
	unconfigured := newResolverPacketPeer(t, "udp4", "127.0.0.1:0")
	options := soarOptions(t, first.LocalAddr().String(), make(ed25519.PublicKey, ed25519.PublicKeySize), testZone)
	options.Resolvers = append(options.Resolvers, second.LocalAddr().String())
	outbound := newTestOutbound(t, options)
	base := outbound.dialer
	opened := make(chan *boundResolverTestConn, 2)
	outbound.dialer = resolverTestDialer{
		listen: func(ctx context.Context, destination M.Socksaddr) (net.PacketConn, error) {
			if destination.String() != options.Resolvers[0] && destination.String() != options.Resolvers[1] {
				return nil, fmt.Errorf("unexpected destination %s", destination)
			}
			conn, err := base.ListenPacket(ctx, destination)
			if err != nil {
				return nil, err
			}
			bound := &boundResolverTestConn{PacketConn: conn, destination: destination, closed: make(chan struct{})}
			opened <- bound
			return bound, nil
		},
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	conn, err := outbound.config.ListenPacket(ctx, "udp", ":0")
	require.NoError(t, err)
	defer conn.Close()
	boundFirst := waitResolverPacketEvent(t, opened)
	boundSecond := waitResolverPacketEvent(t, opened)
	require.NotEqual(t, boundFirst.destination, boundSecond.destination)
	exchangeResolverPackets(t, conn, first, second)
	_, err = conn.WriteTo([]byte("stray"), unconfigured.LocalAddr())
	require.ErrorContains(t, err, "no soar UDP socket for resolver")
	require.Zero(t, boundFirst.misrouted.Load()+boundSecond.misrouted.Load())

	readError := make(chan error, 1)
	go func() {
		_, _, err := conn.ReadFrom(make([]byte, 32))
		readError <- err
	}()
	cancel()
	waitResolverPacketEvent(t, boundFirst.closed)
	waitResolverPacketEvent(t, boundSecond.closed)
	require.ErrorIs(t, waitResolverPacketEvent(t, readError), net.ErrClosed)
	require.NoError(t, conn.Close())
	require.NoError(t, conn.Close())
}

func TestSoarResolverPacketsContinueWhenOneSocketFails(t *testing.T) {
	peer := newResolverPacketPeer(t, "udp4", "127.0.0.1:0")
	failed := M.ParseSocksaddr("127.0.0.2:53")
	listenErr := errors.New("UDP detour unavailable")
	options := soarOptions(t, failed.String(), make(ed25519.PublicKey, ed25519.PublicKeySize), testZone)
	options.Resolvers = append(options.Resolvers, peer.LocalAddr().String())
	options.TCP = "off"
	outbound := newTestOutbound(t, options)
	base := outbound.dialer
	outbound.dialer = resolverTestDialer{
		listen: func(ctx context.Context, destination M.Socksaddr) (net.PacketConn, error) {
			if destination == failed {
				return nil, listenErr
			}
			return base.ListenPacket(ctx, destination)
		},
	}
	conn, err := outbound.config.ListenPacket(t.Context(), "udp", ":0")
	require.NoError(t, err)
	defer conn.Close()
	_, err = conn.WriteTo([]byte("query"), failed.UDPAddr())
	require.ErrorIs(t, err, listenErr)
	exchangeResolverPackets(t, conn, peer)
}

func TestSoarResolverPacketsCloseSocketsOpenedDuringCancellation(t *testing.T) {
	first := "127.0.0.1:53"
	second := "127.0.0.2:53"
	options := soarOptions(t, first, make(ed25519.PublicKey, ed25519.PublicKeySize), testZone)
	options.Resolvers = append(options.Resolvers, second)
	outbound := newTestOutbound(t, options)
	base := outbound.dialer
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	closed := make(chan *boundResolverTestConn, 2)
	outbound.dialer = resolverTestDialer{
		listen: func(ctx context.Context, destination M.Socksaddr) (net.PacketConn, error) {
			started <- struct{}{}
			<-release
			conn, err := base.ListenPacket(context.WithoutCancel(ctx), destination)
			if err != nil {
				return nil, err
			}
			bound := &boundResolverTestConn{PacketConn: conn, destination: destination, closed: make(chan struct{})}
			closed <- bound
			return bound, nil
		},
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	listenDone := make(chan error, 1)
	go func() {
		conn, err := outbound.config.ListenPacket(ctx, "udp", ":0")
		if conn != nil {
			_ = conn.Close()
		}
		listenDone <- err
	}()
	waitResolverPacketEvent(t, started)
	waitResolverPacketEvent(t, started)
	cancel()
	require.ErrorIs(t, waitResolverPacketEvent(t, listenDone), context.Canceled)
	unblock()
	for range options.Resolvers {
		bound := waitResolverPacketEvent(t, closed)
		waitResolverPacketEvent(t, bound.closed)
	}
}

func TestSoarResolverPacketModesOverTCPOnlyDialer(t *testing.T) {
	for _, mode := range []string{"auto", "on", "only", "off"} {
		t.Run(mode, func(t *testing.T) {
			destination := M.ParseSocksaddr("127.0.0.1:53")
			options := soarOptions(t, destination.String(), make(ed25519.PublicKey, ed25519.PublicKeySize), testZone)
			options.TCP = mode
			outbound := newTestOutbound(t, options)
			listenErr := errors.New("detour is TCP only")
			var udpCalls atomic.Int32
			tcpCalls := make(chan M.Socksaddr, 1)
			outbound.dialer = resolverTestDialer{
				listen: func(context.Context, M.Socksaddr) (net.PacketConn, error) {
					udpCalls.Add(1)
					return nil, listenErr
				},
				dial: func(_ context.Context, network string, target M.Socksaddr) (net.Conn, error) {
					if network != N.NetworkTCP {
						return nil, fmt.Errorf("unexpected network %s", network)
					}
					select {
					case tcpCalls <- target:
					default:
					}
					return nil, errors.New("no upstream server needed for this test")
				},
			}
			client, err := soarlib.NewClient(outbound.config)
			if mode == "off" {
				require.ErrorIs(t, err, listenErr)
				require.Nil(t, client)
			} else {
				require.NoError(t, err)
				defer client.Close()
				if mode == "auto" {
					handshakeCtx, cancel := context.WithCancel(t.Context())
					defer cancel()
					handshake := make(chan error, 1)
					go func() {
						_, err := client.DialContext(handshakeCtx, "tcp", "127.0.0.1:80")
						handshake <- err
					}()
					require.Equal(t, destination, waitResolverPacketEvent(t, tcpCalls))
					cancel()
					require.ErrorIs(t, waitResolverPacketEvent(t, handshake), context.Canceled)
				} else {
					require.Equal(t, destination, waitResolverPacketEvent(t, tcpCalls))
				}
			}
			if mode == "only" {
				require.Zero(t, udpCalls.Load())
			} else {
				require.Equal(t, int32(1), udpCalls.Load())
			}
		})
	}
}

func newResolverPacketPeer(t *testing.T, network, addr string) net.PacketConn {
	t.Helper()
	conn, err := net.ListenPacket(network, addr)
	if err != nil && network == "udp6" {
		t.Skipf("IPv6 loopback unavailable: %v", err)
	}
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func exchangeResolverPackets(t *testing.T, client net.PacketConn, peers ...net.PacketConn) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	require.NoError(t, client.SetDeadline(deadline))
	wantReplies := make(map[string]string)
	buffer := make([]byte, 32)
	for index, peer := range peers {
		require.NoError(t, peer.SetDeadline(deadline))
		query, reply := fmt.Sprintf("query %d", index), fmt.Sprintf("reply %d", index)
		_, err := client.WriteTo([]byte(query), peer.LocalAddr())
		require.NoError(t, err)
		n, from, err := peer.ReadFrom(buffer)
		require.NoError(t, err)
		require.Equal(t, query, string(buffer[:n]))
		_, err = peer.WriteTo([]byte(reply), from)
		require.NoError(t, err)
		wantReplies[peer.LocalAddr().String()] = reply
	}
	for range peers {
		n, from, err := client.ReadFrom(buffer)
		require.NoError(t, err)
		require.Equal(t, wantReplies[from.String()], string(buffer[:n]))
		delete(wantReplies, from.String())
	}
}

type resolverTestDialer struct {
	listen func(context.Context, M.Socksaddr) (net.PacketConn, error)
	dial   func(context.Context, string, M.Socksaddr) (net.Conn, error)
}

func (d resolverTestDialer) ListenPacket(ctx context.Context, destination M.Socksaddr) (net.PacketConn, error) {
	return d.listen(ctx, destination)
}

func (d resolverTestDialer) DialContext(ctx context.Context, network string, destination M.Socksaddr) (net.Conn, error) {
	return d.dial(ctx, network, destination)
}

type boundResolverTestConn struct {
	net.PacketConn
	destination M.Socksaddr
	misrouted   atomic.Int32
	closed      chan struct{}
}

func (c *boundResolverTestConn) WriteTo(p []byte, addr net.Addr) (int, error) {
	if M.SocksaddrFromNet(addr).Unwrap() != c.destination {
		c.misrouted.Add(1)
		return 0, fmt.Errorf("socket bound to %s, received destination %s", c.destination, addr)
	}
	return c.PacketConn.WriteTo(p, addr)
}

func (c *boundResolverTestConn) Close() error {
	defer close(c.closed)
	return c.PacketConn.Close()
}

func waitResolverPacketEvent[T any](t *testing.T, event <-chan T) T {
	t.Helper()
	select {
	case value := <-event:
		return value
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for resolver packet event")
		var zero T
		return zero
	}
}
