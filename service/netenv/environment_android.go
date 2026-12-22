//go:build android

package netenv

import "net"

// Nameservers returns nothing on Android, as only the configured resolvers are used.
func Nameservers() []Nameserver {
	return nil
}

func Gateways() []net.IP {
	return nil
}
