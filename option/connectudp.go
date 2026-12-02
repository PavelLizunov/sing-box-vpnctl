package option

import "github.com/sagernet/sing/common/json/badoption"

const ConnectUDPType = "connect-udp"

type ConnectUDPOutboundOptions struct {
	DialerOptions
	ServerOptions
	Username string                `json:"username"`
	Password string                `json:"password"`
	TLS      *ConnectUDPTLSOptions `json:"tls"`
}

type ConnectUDPTLSOptions struct {
	Enabled         bool                       `json:"enabled"`
	ServerName      string                     `json:"server_name,omitempty"`
	Certificate     badoption.Listable[string] `json:"certificate,omitempty"`
	CertificatePath string                     `json:"certificate_path,omitempty"`
}
