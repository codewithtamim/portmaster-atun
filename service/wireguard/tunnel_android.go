//go:build android

package wireguard

import (
	"sync"
	"time"

	"github.com/safing/portmaster/base/utils/aprotect"
)

// vpnDownGrace is how long the device is kept without a TUN. The app briefly
// stops the TUN to rebuild it on network changes.
const vpnDownGrace = 30 * time.Second

type vpnState struct {
	lock   sync.Mutex
	up     bool
	downAt time.Time
}

// SetTunnelUp sets whether the TUN of the VPN is running. The device only runs while it is.
func (w *WireGuard) SetTunnelUp(up bool) {
	w.vpn.lock.Lock()
	changed := w.vpn.up != up
	w.vpn.up = up
	if changed && !up {
		w.vpn.downAt = time.Now()
	}
	w.vpn.lock.Unlock()

	if !changed {
		return
	}
	w.nudge()
	if !up {
		time.AfterFunc(vpnDownGrace, w.nudge)
	}
}

func (w *WireGuard) vpnUp() bool {
	w.vpn.lock.Lock()
	defer w.vpn.lock.Unlock()

	if w.vpn.up {
		return true
	}
	// The app removes the protector when the VPN is turned off, but not for a rebuild.
	return aprotect.HasProtector() && !w.vpn.downAt.IsZero() && time.Since(w.vpn.downAt) < vpnDownGrace
}
