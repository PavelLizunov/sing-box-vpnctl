//go:build !with_connectudp

package include

import (
	"testing"

	"github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json"
	"github.com/stretchr/testify/require"
)

func TestConnectUDPDisabledConfig(t *testing.T) {
	ctx := Context(t.Context())
	options, err := json.UnmarshalExtendedContext[option.Options](ctx, []byte(`{
		"outbounds":[{"type":"connect-udp","server":"127.0.0.1","server_port":443,
		"username":"user","password":"password","tls":{"enabled":true}}]
	}`))
	require.NoError(t, err)
	_, err = box.New(box.Options{Context: ctx, Options: options})
	require.ErrorContains(t, err, "rebuild with -tags with_connectudp")
}
