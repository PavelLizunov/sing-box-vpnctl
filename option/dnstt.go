package option

type DNSTTOutboundOptions struct {
	DialerOptions
	ServerOptions
	FallbackResolvers []ServerOptions `json:"fallback_resolvers,omitempty"`
	Domain            string          `json:"domain"`
	PublicKey         string          `json:"public_key"`
}
