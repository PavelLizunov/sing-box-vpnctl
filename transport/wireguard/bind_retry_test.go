//go:build with_gvisor

package wireguard

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"net"
	"net/netip"
	"syscall"
	"testing"
	"time"

	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing/common/control"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
	"github.com/sagernet/sing/service"
	"github.com/sagernet/sing/service/pause"

	"github.com/stretchr/testify/require"
)

type resumeDialer struct {
	N.DefaultDialer
}

func (*resumeDialer) UDPListenerControl() (control.Func, bool) {
	return nil, false
}

func TestEndpointNetworkPauseResume(t *testing.T) {
	ctx := pause.WithDefaultManager(t.Context())
	manager := service.FromContext[pause.Manager](ctx)
	manager.NetworkPause()
	addr := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)}
	holder, err := net.ListenUDP("udp4", addr)
	require.NoError(t, err)
	defer holder.Close()
	addr = holder.LocalAddr().(*net.UDPAddr)
	ep, err := NewEndpoint(EndpointOptions{
		Context: ctx, Logger: log.NewNOPFactory().Logger(), Dialer: &resumeDialer{},
		Address:    []netip.Prefix{netip.MustParsePrefix("192.0.2.1/32")},
		PrivateKey: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x11}, 32)),
		ListenPort: uint16(addr.Port), Workers: 1,
		Peers: []PeerOptions{{
			PublicKey:  base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x22}, 32)),
			AllowedIPs: []netip.Prefix{netip.MustParsePrefix("192.0.2.2/32")},
		}},
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		done := make(chan error, 1)
		go func() { done <- ep.Close() }()
		select {
		case err := <-done:
			require.NoError(t, err)
		case <-time.After(5 * time.Second):
			t.Error("closing WireGuard endpoint stalled")
		}
	})
	require.NoError(t, ep.Start(false))
	require.NoError(t, ep.Start(true))
	retrying := func() bool {
		return ep.bindRetry.Load() != nil
	}
	require.False(t, retrying())
	manager.NetworkWake()
	require.Eventually(t, retrying, 5*time.Second, 10*time.Millisecond)
	require.NoError(t, holder.Close())
	portActive := func() bool {
		ep.stateAccess.Lock()
		defer ep.stateAccess.Unlock()
		conn, err := net.ListenUDP("udp4", addr)
		if err == nil {
			conn.Close()
			return false
		}
		return errors.Is(err, syscall.EADDRINUSE)
	}
	require.Eventually(t, func() bool { return !retrying() && portActive() }, 5*time.Second, 20*time.Millisecond)
	for range 3 {
		manager.NetworkPause()
		require.Eventually(t, func() bool { return !portActive() }, 5*time.Second, 20*time.Millisecond)
		require.NoError(t, ep.BindUpdate())
		require.False(t, portActive())
		manager.NetworkWake()
		require.Eventually(t, portActive, 5*time.Second, 20*time.Millisecond)
	}
	manager.NetworkPause()
	require.Eventually(t, func() bool { return !portActive() }, 5*time.Second, 20*time.Millisecond)
	blocker, err := net.ListenUDP("udp4", addr)
	require.NoError(t, err)
	defer blocker.Close()
	manager.NetworkWake()
	require.Eventually(t, retrying, 5*time.Second, 10*time.Millisecond)
	manager.NetworkPause()
	require.Eventually(t, func() bool { return !retrying() }, 5*time.Second, 10*time.Millisecond)
	require.NoError(t, blocker.Close())
	// Race: A background port probe can outlive its deadline and steal the next listener's bind.
	for until := time.Now().Add(400 * time.Millisecond); time.Now().Before(until); {
		require.False(t, portActive())
		time.Sleep(20 * time.Millisecond)
	}

	occupied, err := net.ListenUDP("udp4", addr)
	require.NoError(t, err)
	defer occupied.Close()
	manager.NetworkWake()
	require.Eventually(t, retrying, 5*time.Second, 10*time.Millisecond)
	ep.stateAccess.Lock()
	err = ep.refreshBindLocked(true, len(bindRetryDelays))
	ep.stateAccess.Unlock()
	require.Error(t, err)
	pending := ep.bindRetry.Load()
	require.NotNil(t, pending)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	ep.retryBindOnDemand(canceled)
	require.Same(t, pending, ep.bindRetry.Load())
	ep.retryBindOnDemand(ctx)
	blocked := ep.bindRetry.Load()
	require.NotNil(t, blocked)
	require.NotSame(t, pending, blocked)
	require.NotNil(t, blocked.timer)
	require.NoError(t, occupied.Close())
	ep.retryBindOnDemand(ctx)
	require.Same(t, blocked, ep.bindRetry.Load())
	require.False(t, portActive())
	ep.stateAccess.Lock()
	blocked.nextDemand = time.Now()
	ep.stateAccess.Unlock()
	packet, err := ep.ListenPacket(ctx, M.ParseSocksaddr("192.0.2.2:53"))
	require.NoError(t, err)
	defer packet.Close()
	require.False(t, retrying())
	require.True(t, portActive())
	manager.NetworkPause()
	require.Eventually(t, func() bool { return !portActive() }, 5*time.Second, 20*time.Millisecond)
	listener, err := net.ListenUDP("udp4", addr)
	require.NoError(t, err)
	defer listener.Close()
	manager.NetworkWake()
	require.Eventually(t, retrying, 5*time.Second, 10*time.Millisecond)
	ep.stateAccess.Lock()
	err = ep.refreshBindLocked(true, len(bindRetryDelays))
	ep.stateAccess.Unlock()
	require.ErrorIs(t, err, syscall.EADDRINUSE)
	slow := ep.bindRetry.Load()
	require.NotNil(t, slow)
	require.NotNil(t, slow.timer)
	require.NoError(t, listener.Close())
	require.True(t, slow.timer.Reset(10*time.Millisecond))
	require.Eventually(t, func() bool { return !retrying() && portActive() }, 5*time.Second, 20*time.Millisecond)
}
