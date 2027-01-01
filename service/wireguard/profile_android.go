//go:build android

package wireguard

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	profileSchema = 1

	minMTU            = 1280 // Minimum of IPv6.
	maxTunnelMTU      = 1420
	wireGuardOverhead = 80 // WireGuard, UDP and IPv6 headers.

	keyLen = 32

	maxProfileDoc  = 64 << 10
	maxNameRunes   = 256
	maxIDLen       = 128
	maxAddresses   = 16
	maxPeers       = 64
	maxAllowedIPs  = 1024
	maxEndpointLen = 253
)

// Profile is a WireGuard config, as parsed from the config file by the app.
type Profile struct {
	Schema     int            `json:"schema"`
	ID         string         `json:"id"`
	Name       string         `json:"name"`
	PrivateKey string         `json:"privateKey"`
	Addresses  []netip.Prefix `json:"addresses"`
	// MTU is accepted, but ignored. See tunnelMTU.
	MTU   int    `json:"mtu"`
	Peers []Peer `json:"peers"`

	capturesV4 bool
	capturesV6 bool
}

// Peer is a WireGuard peer.
type Peer struct {
	PublicKey    string         `json:"publicKey"`
	PresharedKey string         `json:"presharedKey"`
	AllowedIPs   []netip.Prefix `json:"allowedIps"`
	EndpointHost string         `json:"endpointHost"`
	EndpointPort uint16         `json:"endpointPort"`
	Keepalive    uint16         `json:"keepalive"`
}

// ParseProfile decodes and validates a profile document.
func ParseProfile(doc string) (*Profile, error) {
	if len(doc) > maxProfileDoc {
		return nil, fmt.Errorf("%w: document is %d bytes, max %d", ErrBadProfile, len(doc), maxProfileDoc)
	}

	var p Profile
	dec := json.NewDecoder(strings.NewReader(doc))
	dec.DisallowUnknownFields()
	err := dec.Decode(&p)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrBadProfile, err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w: data after the document", ErrBadProfile)
	}
	err = p.Validate()
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// Validate checks the profile and sets the captured address families.
func (p *Profile) Validate() error {
	if p.Schema != profileSchema {
		return fmt.Errorf("%w: schema %d, want %d", ErrBadProfile, p.Schema, profileSchema)
	}
	if strings.TrimSpace(p.Name) == "" {
		return fmt.Errorf("%w: no name", ErrBadProfile)
	}
	if utf8.RuneCountInString(p.Name) > maxNameRunes {
		return fmt.Errorf("%w: name is longer than %d characters", ErrBadProfile, maxNameRunes)
	}
	if len(p.ID) > maxIDLen {
		return fmt.Errorf("%w: id is longer than %d bytes", ErrBadProfile, maxIDLen)
	}
	err := checkKey("private key", p.PrivateKey)
	if err != nil {
		return err
	}
	if len(p.Addresses) == 0 {
		return fmt.Errorf("%w: no interface address", ErrBadProfile)
	}
	if len(p.Addresses) > maxAddresses {
		return fmt.Errorf("%w: more than %d interface addresses", ErrBadProfile, maxAddresses)
	}
	var hasV4, hasV6 bool
	for _, prefix := range p.Addresses {
		switch {
		case !prefix.IsValid():
			return fmt.Errorf("%w: invalid interface address", ErrBadProfile)
		case prefix.Addr().Is4():
			hasV4 = true
		default:
			hasV6 = true
		}
	}
	if len(p.Peers) == 0 {
		return fmt.Errorf("%w: no peers", ErrBadProfile)
	}
	if len(p.Peers) > maxPeers {
		return fmt.Errorf("%w: more than %d peers", ErrBadProfile, maxPeers)
	}

	allowed, err := p.validatePeers()
	if err != nil {
		return err
	}

	// A family is only captured if the tunnel can both source and route it, as
	// wireguard-go silently drops everything else.
	allowsV4, allowsV6 := coversFamily(allowed, true), coversFamily(allowed, false)
	if !allowsV4 && !allowsV6 {
		return fmt.Errorf("%w: %w", ErrBadProfile, ErrSplitTunnel)
	}
	p.capturesV4 = allowsV4 && hasV4
	p.capturesV6 = allowsV6 && hasV6
	if !p.capturesV4 && !p.capturesV6 {
		return fmt.Errorf("%w: no interface address in a routed family", ErrBadProfile)
	}

	return nil
}

func (p *Profile) validatePeers() ([]netip.Prefix, error) {
	var allowed []netip.Prefix
	for i := range p.Peers {
		peer := &p.Peers[i]
		err := checkKey("public key", peer.PublicKey)
		if err != nil {
			return nil, err
		}
		if peer.PresharedKey != "" {
			err = checkKey("preshared key", peer.PresharedKey)
			if err != nil {
				return nil, err
			}
		}
		// An IPv6 literal must be shown and resolved as an address, not a name.
		peer.EndpointHost = endpointHost(peer.EndpointHost)
		if peer.EndpointHost == "" || peer.EndpointPort == 0 {
			return nil, fmt.Errorf("%w: peer has no endpoint", ErrBadProfile)
		}
		if len(peer.EndpointHost) > maxEndpointLen {
			return nil, fmt.Errorf("%w: peer endpoint is longer than %d bytes", ErrBadProfile, maxEndpointLen)
		}
		if len(peer.AllowedIPs) == 0 {
			return nil, fmt.Errorf("%w: peer has no allowed ips", ErrBadProfile)
		}
		if len(peer.AllowedIPs) > maxAllowedIPs {
			return nil, fmt.Errorf("%w: peer has more than %d allowed ips", ErrBadProfile, maxAllowedIPs)
		}
		for _, prefix := range peer.AllowedIPs {
			if !prefix.IsValid() {
				return nil, fmt.Errorf("%w: invalid allowed ip", ErrBadProfile)
			}
		}
		allowed = append(allowed, peer.AllowedIPs...)
	}

	return allowed, nil
}

// coversFamily returns whether the prefixes hold a default route, as a /0 or as two
// /1. The app's ProfileCodec.capturesDefaultRoute must apply the same rule.
func coversFamily(prefixes []netip.Prefix, v4 bool) bool {
	var lowHalf, highHalf bool
	for _, prefix := range prefixes {
		if prefix.Addr().Is4() != v4 {
			continue
		}
		switch prefix.Bits() {
		case 0:
			return true
		case 1:
			if prefix.Addr().AsSlice()[0]&0x80 == 0 {
				lowHalf = true
			} else {
				highHalf = true
			}
		}
	}
	return lowHalf && highHalf
}

// Captures returns which address families the tunnel can carry.
func (p *Profile) Captures() (v4, v6 bool) {
	return p.capturesV4, p.capturesV6
}

// InterfaceAddrs returns the interface addresses without duplicates, which gVisor rejects.
func (p *Profile) InterfaceAddrs() []netip.Addr {
	addrs := make([]netip.Addr, 0, len(p.Addresses))
	for _, prefix := range p.Addresses {
		if !slices.Contains(addrs, prefix.Addr()) {
			addrs = append(addrs, prefix.Addr())
		}
	}
	return addrs
}

// UAPI returns the config for device.IpcSet. It includes the private key.
func (p *Profile) UAPI(resolved map[int]netip.AddrPort) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "private_key=%s\nreplace_peers=true\n", mustHex(p.PrivateKey))
	for i, peer := range p.Peers {
		fmt.Fprintf(&sb, "public_key=%s\n", mustHex(peer.PublicKey))
		for _, allowed := range peer.AllowedIPs {
			fmt.Fprintf(&sb, "allowed_ip=%s\n", allowed)
		}
		if endpoint, ok := resolved[i]; ok {
			fmt.Fprintf(&sb, "endpoint=%s\n", endpoint)
		}
		if peer.Keepalive > 0 {
			fmt.Fprintf(&sb, "persistent_keepalive_interval=%d\n", peer.Keepalive)
		}
		if peer.PresharedKey != "" {
			fmt.Fprintf(&sb, "preshared_key=%s\n", mustHex(peer.PresharedKey))
		}
	}
	return sb.String()
}

// EndpointUAPI returns a config update that only sets the resolved endpoints.
func (p *Profile) EndpointUAPI(resolved map[int]netip.AddrPort) string {
	var sb strings.Builder
	for i, peer := range p.Peers {
		if endpoint, ok := resolved[i]; ok {
			fmt.Fprintf(&sb, "public_key=%s\nupdate_only=true\nendpoint=%s\n", mustHex(peer.PublicKey), endpoint)
		}
	}
	return sb.String()
}

// Meta is the part of a profile that holds no secrets.
type Meta struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	CapturesV4 bool   `json:"capturesV4"`
	CapturesV6 bool   `json:"capturesV6"`
}

// Meta returns the metadata of the profile.
func (p *Profile) Meta() Meta {
	return Meta{
		ID:         p.ID,
		Name:       p.Name,
		CapturesV4: p.capturesV4,
		CapturesV6: p.capturesV6,
	}
}

func checkKey(what, encoded string) error {
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return fmt.Errorf("%w: %s is not base64", ErrBadProfile, what)
	}
	if len(raw) != keyLen {
		return fmt.Errorf("%w: %s is %d bytes, want %d", ErrBadProfile, what, len(raw), keyLen)
	}
	return nil
}

// mustHex returns an empty string for an invalid key, which wireguard-go rejects.
func mustHex(encoded string) string {
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(raw) != keyLen {
		return ""
	}
	return hex.EncodeToString(raw)
}
