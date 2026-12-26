package v2raywebsocket

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/sagernet/sing-box/common/tls"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json/badoption"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
	"github.com/sagernet/ws"
)

type hostTestDialer struct {
	N.DefaultDialer
	local M.Socksaddr
}

func (d *hostTestDialer) DialContext(ctx context.Context, network string, dst M.Socksaddr) (net.Conn, error) {
	if dst.String() != "192.0.2.1:8443" {
		return nil, fmt.Errorf("unexpected WebSocket destination %s", dst)
	}
	return d.DefaultDialer.DialContext(ctx, network, d.local)
}

func TestWebSocketClientHost(t *testing.T) {
	for _, tc := range []struct {
		name, serverName, host, wantHost, wantSNI string
		plain, disableSNI                         bool
	}{
		{name: "tls_name", serverName: "edge.test", wantHost: "edge.test", wantSNI: "edge.test"},
		{name: "explicit_host", serverName: "edge.test", host: "origin.test:9443", wantHost: "origin.test:9443", wantSNI: "edge.test"},
		{name: "ipv6", serverName: "2001:db8::1", wantHost: "[2001:db8::1]"},
		{name: "implicit_tls_name", wantHost: "192.0.2.1"},
		{name: "disabled_sni", serverName: "edge.test", disableSNI: true, wantHost: "edge.test"},
		{name: "plain", plain: true, wantHost: "192.0.2.1:8443"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upgraded := make(chan error, 1)
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if (r.TLS == nil) != tc.plain {
					t.Errorf("TLS present = %t, want %t", r.TLS != nil, !tc.plain)
				}
				if r.Host != tc.wantHost {
					t.Errorf("Upgrade Host = %q, want %q", r.Host, tc.wantHost)
				}
				if r.TLS != nil && r.TLS.ServerName != tc.wantSNI {
					t.Errorf("SNI = %q, want %q", r.TLS.ServerName, tc.wantSNI)
				}
				conn, _, _, err := ws.UpgradeHTTP(r, w)
				upgraded <- err
				if conn != nil {
					conn.Close()
				}
			}))
			if tc.plain {
				server.Start()
			} else {
				server.StartTLS()
			}
			defer server.Close()

			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			dst := M.ParseSocksaddr("192.0.2.1:8443")
			config, err := tls.NewClient(ctx, nil, dst.AddrString(), option.OutboundTLSOptions{
				Enabled:    !tc.plain,
				ServerName: tc.serverName,
				DisableSNI: tc.disableSNI,
				Insecure:   true,
			})
			if err != nil {
				t.Fatal(err)
			}
			opts := option.V2RayWebsocketOptions{Path: "/ws"}
			if tc.host != "" {
				opts.Headers = badoption.HTTPHeader{"Host": {tc.host}}
			}
			dialer := &hostTestDialer{local: M.SocksaddrFromNet(server.Listener.Addr()).Unwrap()}
			client, err := NewClient(ctx, dialer, dst, opts, config)
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			conn, err := client.DialContext(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			select {
			case err := <-upgraded:
				if err != nil {
					t.Fatal(err)
				}
			case <-ctx.Done():
				t.Fatal("no WebSocket Upgrade observed", ctx.Err())
			}
		})
	}
}
