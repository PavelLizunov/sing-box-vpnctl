package option

import "github.com/sagernet/sing/common/json/badoption"

const SoarType = "soar"

type SoarOutboundOptions struct {
	DialerOptions

	Zone            string             `json:"zone"`
	ServerPublicKey string             `json:"server_public_key"`
	Resolvers       []string           `json:"resolvers"`
	TCP             string             `json:"tcp,omitempty" enum:"auto,on,only,off"`
	SafeQName       int                `json:"safe_qname,omitempty"`
	MaxQName        int                `json:"max_qname,omitempty"`
	SessionIdle     badoption.Duration `json:"session_idle,omitempty"`
	MaxStreams      int                `json:"max_streams,omitempty"`
}
