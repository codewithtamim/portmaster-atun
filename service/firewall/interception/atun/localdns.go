//go:build android

package atun

import (
	"net"
	"net/netip"
	"sync/atomic"

	"github.com/safing/portmaster/base/log"
)

// localDNSHosts are routed into the TUN only to filter DNS. Other traffic to them is
// accepted without a verdict, as local traffic bypasses the TUN.
var localDNSHosts atomic.Pointer[map[netip.Addr]struct{}]

// SetLocalDNSHosts sets the local DNS servers that are routed into the TUN.
func SetLocalDNSHosts(hosts []string) {
	set := make(map[netip.Addr]struct{}, len(hosts))
	for _, h := range hosts {
		addr, err := netip.ParseAddr(h)
		if err != nil {
			log.Warningf("atun: ignoring local DNS host %q: %s", h, err)
			continue
		}
		set[addr.Unmap()] = struct{}{}
	}
	localDNSHosts.Store(&set)
}

func isLocalDNSHost(ip net.IP) bool {
	set := localDNSHosts.Load()
	if set == nil || len(*set) == 0 {
		return false
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	_, found := (*set)[addr.Unmap()]
	return found
}
