//go:build !android

package intel

import "net"

// MatchIP returns the IP address to check rules, filter lists and location data
// against.
func (e *Entity) MatchIP() net.IP {
	return e.IP
}
