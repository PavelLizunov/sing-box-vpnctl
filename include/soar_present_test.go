//go:build with_soar

package include

import (
	"context"
	"encoding/base64"
	"testing"

	"github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json"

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
