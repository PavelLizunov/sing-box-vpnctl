//go:build with_soar

package soar

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/sagernet/sing-box/option"
)

const (
	Type = "soar"

	helloPayload         = 2 + 32
	serverKeySize        = ed25519.PublicKeySize
	maxNameLength        = 253
	maxLabelLength       = 63
	maxStreamsCap        = 256
	minSessionIdle       = 10 * time.Second
	maxDestinationLength = 255
	defaultSafeQName     = 101
)

type tunnelConfig struct {
	zone        string
	serverKey   ed25519.PublicKey
	resolvers   []string
	tcp         string
	safeQName   int
	maxQName    int
	sessionIdle time.Duration
	maxStreams  int
}

func build(options option.SoarOutboundOptions) (tunnelConfig, error) {
	safeQName, maxQName := options.SafeQName, options.MaxQName
	if safeQName < 0 || maxQName < 0 {
		return tunnelConfig{}, errors.New("soar outbound: safe_qname and max_qname must not be negative")
	}
	if maxQName > maxNameLength {
		return tunnelConfig{}, errors.New("soar outbound: max_qname must not exceed " + strconv.Itoa(maxNameLength))
	}
	if maxQName > 0 && safeQName > maxQName {
		return tunnelConfig{}, errors.New("soar outbound: safe_qname must not exceed max_qname")
	}
	safeQName, maxQName = effectiveQNameLimits(safeQName, maxQName)
	zone, err := buildZone(options.Zone, safeQName)
	if err != nil {
		return tunnelConfig{}, err
	}
	serverKey, err := buildServerKey(options.ServerPublicKey)
	if err != nil {
		return tunnelConfig{}, err
	}
	resolvers, err := buildResolvers(options.Resolvers)
	if err != nil {
		return tunnelConfig{}, err
	}
	tcp := strings.TrimSpace(options.TCP)
	switch tcp {
	case "":
		tcp = "auto"
	case "auto", "on", "only", "off":
	default:
		return tunnelConfig{}, errors.New("soar outbound: tcp must be auto, on, only or off, not " + strconv.Quote(tcp))
	}
	sessionIdle := time.Duration(options.SessionIdle)
	if sessionIdle != 0 && sessionIdle < minSessionIdle {
		return tunnelConfig{}, errors.New("soar outbound: session_idle must be at least " + minSessionIdle.String())
	}
	maxStreams := options.MaxStreams
	if maxStreams < 0 || maxStreams > maxStreamsCap {
		return tunnelConfig{}, errors.New("soar outbound: max_streams must be between 1 and " + strconv.Itoa(maxStreamsCap))
	}
	return tunnelConfig{
		zone:        zone,
		serverKey:   serverKey,
		resolvers:   resolvers,
		tcp:         tcp,
		safeQName:   safeQName,
		maxQName:    maxQName,
		sessionIdle: sessionIdle,
		maxStreams:  maxStreams,
	}, nil
}

func buildZone(value string, safeQName int) (string, error) {
	zone := strings.TrimSuffix(strings.TrimSpace(value), ".")
	if zone == "" {
		return "", errors.New("soar outbound: missing zone")
	}
	for i := 0; i < len(zone); i++ {
		if zone[i] < '!' || zone[i] > '~' {
			return "", errors.New("soar outbound: zone must be printable ASCII")
		}
	}
	for _, label := range strings.Split(zone, ".") {
		if label == "" || len(label) > maxLabelLength {
			return "", errors.New("soar outbound: zone labels must be 1 to " + strconv.Itoa(maxLabelLength) + " bytes")
		}
	}
	if capacity := zonePayloadCapacity(len(zone), safeQName); capacity < helloPayload {
		return "", errors.New("soar outbound: zone is too long to carry the handshake in a " + strconv.Itoa(safeQName) + "-character query name; shorten the zone or raise safe_qname and max_qname")
	}
	return strings.ToLower(zone), nil
}

// Quirk: the library defaults SafeQName to 101 and MaxQName to 253, clamps MaxQName to 253 and then SafeQName to MaxQName.
func effectiveQNameLimits(safeQName int, maxQName int) (int, int) {
	if safeQName == 0 {
		safeQName = defaultSafeQName
	}
	if maxQName == 0 {
		maxQName = maxNameLength
	}
	maxQName = min(maxQName, maxNameLength)
	return min(safeQName, maxQName), maxQName
}

// Protocol: this is the query-name capacity formula fixed by section 3.1 of the Soar specification.
func zonePayloadCapacity(zoneLength, nameLength int) int {
	avail := min(nameLength, maxNameLength) - zoneLength - 1
	chars := avail
	for chars > 0 && chars+(chars-1)/maxLabelLength > avail {
		chars--
	}
	if chars <= 0 {
		return 0
	}
	return chars * 5 / 8
}

func buildServerKey(value string) (ed25519.PublicKey, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, errors.New("soar outbound: missing server_public_key")
	}
	decoded, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		return nil, errors.New("soar outbound: server_public_key must be standard base64")
	}
	if len(decoded) != serverKeySize {
		return nil, errors.New("soar outbound: server_public_key must be a " + strconv.Itoa(serverKeySize) + "-byte Ed25519 public key")
	}
	return ed25519.PublicKey(decoded), nil
}

func buildResolvers(values []string) ([]string, error) {
	resolvers := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		if strings.TrimSpace(value) == "" {
			continue
		}
		address, err := parseResolver(value)
		if err != nil {
			return nil, err
		}
		if seen[address.String()] {
			continue
		}
		seen[address.String()] = true
		resolvers = append(resolvers, address.String())
	}
	if len(resolvers) == 0 {
		return nil, errors.New("soar outbound: resolvers is empty")
	}
	return resolvers, nil
}

func parseResolver(value string) (netip.AddrPort, error) {
	value = strings.TrimSpace(value)
	if address, err := netip.ParseAddrPort(value); err == nil {
		if address.Port() == 0 {
			return netip.AddrPort{}, errors.New("soar outbound: resolver " + strconv.Quote(value) + " has port 0")
		}
		addr := address.Addr().Unmap()
		if addr.IsUnspecified() {
			return netip.AddrPort{}, errors.New("soar outbound: resolver " + strconv.Quote(value) + " is an unspecified address")
		}
		return netip.AddrPortFrom(addr, address.Port()), nil
	}
	address, err := netip.ParseAddr(value)
	if err != nil {
		return netip.AddrPort{}, errors.New("soar outbound: resolver " + strconv.Quote(value) + " must be an IP literal, optionally with a port")
	}
	address = address.Unmap()
	if address.IsUnspecified() {
		return netip.AddrPort{}, errors.New("soar outbound: resolver " + strconv.Quote(value) + " is an unspecified address")
	}
	return netip.AddrPortFrom(address, 53), nil
}
