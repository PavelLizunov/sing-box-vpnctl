//go:build !with_connectudp

package include

import (
	"context"
	"errors"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
)

func registerConnectUDPOutbound(registry *outbound.Registry) {
	outbound.Register[option.ConnectUDPOutboundOptions](registry, option.ConnectUDPType, func(context.Context, adapter.Router, log.ContextLogger, string, option.ConnectUDPOutboundOptions) (adapter.Outbound, error) {
		return nil, errors.New("connect-udp is not included in this build, rebuild with -tags with_connectudp")
	})
}
