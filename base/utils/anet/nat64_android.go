//go:build android

package anet

import (
	"net"
	"net/netip"
	"slices"
)

var wellKnownNat64 = netip.MustParsePrefix("64:ff9b::/96") // RFC 6052

func nat64PrefixOf(uplink *NetworkInterface) netip.Prefix {
	if uplink == nil {
		return netip.Prefix{}
	}
	prefix, err := netip.ParsePrefix(uplink.Nat64Prefix)
	// Android's 464XLAT only supports /96 prefixes.
	if err != nil || !prefix.Addr().Is6() || prefix.Bits() != 96 {
		return netip.Prefix{}
	}
	return prefix.Masked()
}

// Nat64Prefix returns the NAT64 prefix of the uplink, if it has one.
func Nat64Prefix() (netip.Prefix, bool) {
	mu.RLock()
	defer mu.RUnlock()
	return nat64Prefix, nat64Prefix.IsValid()
}

// EmbeddedIPv4 returns the IPv4 address embedded in a NAT64 address, or nil if
// it is not within the prefix of the uplink or the well-known prefix.
func EmbeddedIPv4(ip net.IP) net.IP {
	addr, _ := netip.AddrFromSlice(ip)
	prefix, _ := Nat64Prefix()
	if !wellKnownNat64.Contains(addr) && !prefix.Contains(addr) {
		return nil
	}
	return slices.Clone(ip[12:])
}

// SynthesizeNat64 returns the NAT64 address of the IPv4 address, if the uplink has a prefix.
func SynthesizeNat64(v4 net.IP) (net.IP, bool) {
	p, ok := Nat64Prefix()
	v4 = v4.To4()
	if !ok || v4 == nil {
		return nil, false
	}
	b := p.Addr().As16()
	copy(b[12:], v4)
	return net.IP(b[:]), true
}
