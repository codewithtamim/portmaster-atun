//go:build android

package netenv

import "net"

func init() {
	// Ignore the addresses the VPN service falls back to when its default range is in use.
	IgnoreIPsInOnlineStatusCheck = append(IgnoreIPsInOnlineStatusCheck,
		net.IPv4(198, 18, 247, 245),
		net.IPv4(172, 31, 247, 245),
	)
}
