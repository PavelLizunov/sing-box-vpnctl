//go:build with_soar

package include

import (
	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/protocol/soar"
)

func registerSoar(registry *outbound.Registry) {
	soar.RegisterOutbound(registry)
}
