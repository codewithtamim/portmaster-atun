// Package aprotect excludes sockets from the VPN on Android.
package aprotect

// Protector protects sockets with VpnService.protect, so that their traffic is
// not routed back into the TUN. It does not take ownership of the fd.
type Protector interface {
	Protect(fd int32) bool
}
