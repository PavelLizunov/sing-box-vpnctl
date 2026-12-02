package include

import (
	"context"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/option"
	M "github.com/sagernet/sing/common/metadata"

	"github.com/stretchr/testify/require"
)

func TestDNSTTBoxCloseClosesOutbound(t *testing.T) {
	resolver, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = resolver.Close() })
	queried := make(chan struct{}, 1)
	go func() {
		query := make([]byte, 4096)
		for {
			if _, _, err := resolver.ReadFrom(query); err != nil {
				return
			}
			select {
			case queried <- struct{}{}:
			default:
			}
		}
	}()
	address := resolver.LocalAddr().(*net.UDPAddr)

	instance, err := box.New(box.Options{Context: Context(context.Background()), Options: option.Options{
		Log: &option.LogOptions{Level: "warn"},
		Outbounds: []option.Outbound{{
			Type: "dnstt",
			Tag:  "dnstt-out",
			Options: &option.DNSTTOutboundOptions{
				ServerOptions: option.ServerOptions{Server: address.IP.String(), ServerPort: uint16(address.Port)},
				Domain:        "tunnel.test",
				PublicKey:     strings.Repeat("01", 32),
			},
		}},
	}})
	require.NoError(t, err)
	t.Cleanup(func() { _ = instance.Close() })
	require.NoError(t, instance.Start())
	outbound, loaded := instance.Outbound().Outbound("dnstt-out")
	require.True(t, loaded)

	pending := make(chan error, 1)
	go func() {
		conn, err := outbound.DialContext(context.Background(), "tcp", M.ParseSocksaddr("192.0.2.1:22"))
		if conn != nil {
			_ = conn.Close()
		}
		pending <- err
	}()
	select {
	case <-queried:
	case <-time.After(10 * time.Second):
		t.Fatal("the DNSTT outbound sent no query to the configured resolver")
	}

	require.NoError(t, instance.Close())
	select {
	case err := <-pending:
		require.Error(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("Box.Close left the DNSTT session setup running")
	}

	dialCtx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	late, err := outbound.DialContext(dialCtx, "tcp", M.ParseSocksaddr("192.0.2.1:22"))
	if late != nil {
		_ = late.Close()
	}
	require.ErrorIs(t, err, os.ErrClosed)
}
