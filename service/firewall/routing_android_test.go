//go:build android

package firewall

import (
	"net"
	"testing"
)

func TestEndpointListHas(t *testing.T) {
	const list = "1.1.1.2:51820, [2606:4700::1]:443"
	tests := []struct {
		name string
		list string
		ip   string
		port uint16
		want bool
	}{
		{"wireguard port", list, "1.1.1.2", 51820, true},
		{"mapped v4", list, "::ffff:1.1.1.2", 51820, true},
		{"v6 endpoint", list, "2606:4700::1", 443, true},
		// A resolver on the endpoint IP must follow routing and lockdown.
		{"dot on endpoint ip", list, "1.1.1.2", 853, false},
		{"dns on endpoint ip", list, "1.1.1.2", 53, false},
		{"other ip same port", list, "1.0.0.2", 51820, false},
		{"single entry", "1.1.1.2:51820", "1.1.1.2", 51820, true},
		{"empty", "", "1.1.1.2", 51820, false},
		{"garbage", "not-an-endpoint", "1.1.1.2", 51820, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := endpointListHas(tt.list, net.ParseIP(tt.ip), tt.port); got != tt.want {
				t.Errorf("endpointListHas(%q, %s, %d) = %v, want %v", tt.list, tt.ip, tt.port, got, tt.want)
			}
		})
	}
}
