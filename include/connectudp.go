//go:build with_connectudp

package include

import (
	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/protocol/connectudp"
)

func registerConnectUDPOutbound(registry *outbound.Registry) {
	connectudp.RegisterOutbound(registry)
}
