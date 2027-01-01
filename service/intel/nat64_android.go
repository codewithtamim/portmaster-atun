//go:build android

package intel

import (
	"net"

	"github.com/safing/portmaster/base/utils/anet"
)

// MatchIP returns the IP address to check rules, filter lists and location data
// against. For a NAT64 address this is the embedded IPv4 address.
func (e *Entity) MatchIP() net.IP {
	if v4 := anet.EmbeddedIPv4(e.IP); v4 != nil {
		return v4
	}
	return e.IP
}
