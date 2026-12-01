//go:build !with_soar

package include

import (
	"context"
	"testing"

	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"

	"github.com/stretchr/testify/require"
)

func TestSoarOutboundAbsentByDefault(t *testing.T) {
	logger := log.NewNOPFactory().Logger()
	outboundOptions, loaded := OutboundRegistry().CreateOptions("soar")
	require.True(t, loaded, "the default build must still recognise the soar outbound type")
	require.IsType(t, &option.SoarOutboundOptions{}, outboundOptions)
	_, err := OutboundRegistry().CreateOutbound(context.Background(), nil, logger, "soar-out", "soar", outboundOptions)
	require.Error(t, err)
	require.Contains(t, err.Error(), soarNotIncludedMessage)
}
