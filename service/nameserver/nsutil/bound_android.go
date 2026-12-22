//go:build android

package nsutil

import "sync/atomic"

var boundAddress atomic.Pointer[string]

// SetBoundAddress sets the address the nameserver listens on.
func SetBoundAddress(addr string) {
	boundAddress.Store(&addr)
}

// BoundAddress returns the address the nameserver listens on, or an empty string
// if it is not listening yet.
func BoundAddress() string {
	if addr := boundAddress.Load(); addr != nil {
		return *addr
	}
	return ""
}
