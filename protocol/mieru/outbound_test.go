//go:build with_mieru

package mieru

import (
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"testing/synctest"

	mieruclient "github.com/enfein/mieru/v3/apis/client"
	"github.com/sagernet/sing-box/log"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
	"github.com/stretchr/testify/require"
)

type outboundTestClient struct {
	mieruclient.Client
	dial func(context.Context, net.Addr) (net.Conn, error)
}

func (c *outboundTestClient) DialContext(ctx context.Context, addr net.Addr) (net.Conn, error) {
	return c.dial(ctx, addr)
}

func (c *outboundTestClient) Stop() error {
	return nil
}

type outboundTestStream struct {
	net.Conn
	closeCalls int
	closeErr   error
}

func (c *outboundTestStream) Close() error {
	c.closeCalls++
	return c.closeErr
}

func TestOutboundDialOwnership(t *testing.T) {
	destination := M.ParseSocksaddr("192.0.2.1:443")
	methods := []struct {
		name    string
		network string
		dial    func(*Outbound, context.Context) (io.Closer, error)
	}{
		{"DialContext TCP", N.NetworkTCP, func(out *Outbound, ctx context.Context) (io.Closer, error) {
			return out.DialContext(ctx, N.NetworkTCP, destination)
		}},
		{"DialContext UDP", N.NetworkUDP, func(out *Outbound, ctx context.Context) (io.Closer, error) {
			return out.DialContext(ctx, N.NetworkUDP, destination)
		}},
		{"ListenPacket", N.NetworkUDP, func(out *Outbound, ctx context.Context) (io.Closer, error) {
			return out.ListenPacket(ctx, destination)
		}},
	}
	dialErr := errors.New("handshake failed")
	closeErr := errors.New("stream close failed")
	cases := []struct {
		name          string
		dialErr       error
		wantErr       error
		noStream      bool
		cancelPending bool
		closePending  bool
	}{
		{name: "stream and error", dialErr: dialErr, wantErr: dialErr},
		{name: "nil and error", dialErr: dialErr, wantErr: dialErr, noStream: true},
		{name: "success"},
		{name: "cancel during dial", wantErr: context.Canceled, cancelPending: true},
		{name: "close during dial", wantErr: net.ErrClosed, closePending: true},
		{name: "dial error takes precedence", dialErr: dialErr, wantErr: dialErr, cancelPending: true, closePending: true},
	}
	for _, method := range methods {
		for _, tc := range cases {
			t.Run(method.name+"/"+tc.name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					ctx, cancel := context.WithCancel(t.Context())
					defer cancel()
					stream := &outboundTestStream{}
					if tc.wantErr != nil {
						stream.closeErr = closeErr
					}
					out := &Outbound{logger: log.NewNOPFactory().Logger(), started: true}
					out.client = &outboundTestClient{dial: func(_ context.Context, addr net.Addr) (net.Conn, error) {
						require.Equal(t, method.network, addr.Network())
						if tc.cancelPending {
							cancel()
						}
						if tc.closePending {
							require.NoError(t, out.Close())
						}
						if tc.noStream {
							return nil, tc.dialErr
						}
						return stream, tc.dialErr
					}}

					conn, err := method.dial(out, ctx)
					require.True(t, err == tc.wantErr, "dial error = %v, want %v", err, tc.wantErr)
					if tc.wantErr != nil {
						require.True(t, conn == nil, "failed dial returned %T", conn)
						if tc.noStream {
							require.Zero(t, stream.closeCalls)
						} else {
							require.Equal(t, 1, stream.closeCalls)
						}
						return
					}

					require.NotNil(t, conn)
					cancel()
					synctest.Wait()
					require.Zero(t, stream.closeCalls)
					require.NoError(t, conn.Close())
					require.Equal(t, 1, stream.closeCalls)
				})
			})
		}
	}
}
