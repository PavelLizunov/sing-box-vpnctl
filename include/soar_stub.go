//go:build !with_soar

package include

import (
	"context"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	E "github.com/sagernet/sing/common/exceptions"
)

const soarNotIncludedMessage = "soar is not included in this build, rebuild with -tags with_soar"

func registerSoar(registry *outbound.Registry) {
	outbound.Register[option.SoarOutboundOptions](registry, option.SoarType, func(context.Context, adapter.Router, log.ContextLogger, string, option.SoarOutboundOptions) (adapter.Outbound, error) {
		return nil, E.New(soarNotIncludedMessage)
	})
}
