//go:build with_gvisor

package wireguard

import (
	"bytes"
	"encoding/base64"
	"errors"
	"net"
	"net/netip"
	"syscall"
	"testing"
	"time"

	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing/common/control"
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
		ep.stateAccess.Lock()
		defer ep.stateAccess.Unlock()
		return ep.bindRetry != nil
	}
	require.False(t, retrying())
	manager.NetworkWake()
	require.Eventually(t, retrying, 5*time.Second, 10*time.Millisecond)
	require.NoError(t, holder.Close())
	portActive := func() bool {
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
	require.Never(t, portActive, 400*time.Millisecond, 20*time.Millisecond)
}
