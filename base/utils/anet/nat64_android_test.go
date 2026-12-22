//go:build android

package anet

import (
	"net"
	"net/netip"
	"testing"
)

func setNat64ForTest(t *testing.T, prefix string) {
	t.Helper()
	mu.Lock()
	old := nat64Prefix
	if prefix == "" {
		nat64Prefix = netip.Prefix{}
	} else {
		nat64Prefix = netip.MustParsePrefix(prefix)
	}
	mu.Unlock()
	t.Cleanup(func() {
		mu.Lock()
		nat64Prefix = old
		mu.Unlock()
	})
}

func TestEmbeddedIPv4(t *testing.T) {
	setNat64ForTest(t, "2001:db8:64::/96")
	tests := []struct {
		ip   string
		want string
	}{
		{"64:ff9b::101:101", "1.1.1.1"},
		{"2001:db8:64::808:808", "8.8.8.8"},
		{"2001:db8:65::808:808", ""},
		{"2606:4700:4700::1111", ""},
		{"::ffff:1.1.1.1", ""},
		{"1.1.1.1", ""},
	}
	for _, tc := range tests {
		got := EmbeddedIPv4(net.ParseIP(tc.ip))
		switch {
		case tc.want == "" && got != nil:
			t.Errorf("%s: got %s, want none", tc.ip, got)
		case tc.want != "" && !got.Equal(net.ParseIP(tc.want)):
			t.Errorf("%s: got %v, want %s", tc.ip, got, tc.want)
		}
	}
}
