//go:build android

package nameserver

import (
	"github.com/miekg/dns"

	"github.com/safing/portmaster/service/nameserver/nsutil"
)

// setBoundAddress publishes the address, as the port is picked by the system.
func setBoundAddress(s *dns.Server) {
	nsutil.SetBoundAddress(s.PacketConn.LocalAddr().String())
}
