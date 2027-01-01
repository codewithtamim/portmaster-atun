//go:build android

package wireguard

import (
	"context"
	"net/netip"
	"strings"
	"testing"
)

func TestEndpointHost(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]string{
		"[2606:4700:4700::1111]": "2606:4700:4700::1111",
		"2606:4700:4700::1111":   "2606:4700:4700::1111",
		"[fe80::1%wlan0]":        "fe80::1%wlan0",
		"203.0.113.7":            "203.0.113.7",
		"[203.0.113.7]":          "[203.0.113.7]",
		"vpn.example.com":        "vpn.example.com",
		"[vpn.example.com]":      "[vpn.example.com]",
		"[2606:4700::1111":       "[2606:4700::1111",
		"":                       "",
	} {
		if got := endpointHost(in); got != want {
			t.Errorf("endpointHost(%q) = %q, want %q", in, got, want)
		}
	}
}

// Literals must never reach a lookup, which would fail for them.
func TestResolveHostLiterals(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]string{
		"[2606:4700:4700::1111]": "2606:4700:4700::1111",
		"2606:4700:4700::1111":   "2606:4700:4700::1111",
		"203.0.113.7":            "203.0.113.7",
		"::ffff:203.0.113.7":     "203.0.113.7",
	} {
		got, err := resolveHost(context.Background(), in)
		if err != nil {
			t.Errorf("resolveHost(%q): %s", in, err)
			continue
		}
		if got != netip.MustParseAddr(want) {
			t.Errorf("resolveHost(%q) = %s, want %s", in, got, want)
		}
	}
}

// A name is looked up, so it fails here without a resolver instead of parsing.
func TestResolveHostNameIsLookedUp(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if addr, err := resolveHost(ctx, "vpn.example.invalid"); err == nil {
		t.Errorf("resolveHost of a name returned %s without a lookup", addr)
	}
}

func TestParseProfileIPv6Endpoint(t *testing.T) {
	t.Parallel()

	p, err := ParseProfile(validProfile(`"endpointHost": "vpn.example.com"`, `"endpointHost": "[2606:4700:4700::1111]"`))
	if err != nil {
		t.Fatalf("ParseProfile: %s", err)
	}
	if got := p.Peers[0].EndpointHost; got != "2606:4700:4700::1111" {
		t.Errorf("EndpointHost = %q, want the bare address", got)
	}

	resolved := map[int]netip.AddrPort{0: netip.AddrPortFrom(netip.MustParseAddr("2606:4700:4700::1111"), 51820)}
	if uapi := p.EndpointUAPI(resolved); !strings.Contains(uapi, "endpoint=[2606:4700:4700::1111]:51820\n") {
		t.Errorf("uapi has no bracketed endpoint:\n%s", uapi)
	}
}
