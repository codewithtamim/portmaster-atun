//go:build android

package firewall

import (
	"github.com/safing/portmaster/base/utils/aconn"
	"github.com/safing/portmaster/service/mgr"
	"github.com/safing/portmaster/service/wireguard"
)

func startDeviceStateWatch() {
	// Don't block the thread of the app that reports the change.
	reevaluation := module.mgr.NewWorkerMgr(
		"re-evaluate connections after device state change",
		func(*mgr.WorkerCtx) error {
			resetAllConnectionVerdicts()
			return nil
		},
		nil,
	)
	aconn.SetOnDeviceStateChange(reevaluation.Go)
}

func prepWireGuardWatch() {
	i, ok := module.instance.(interface{ WireGuard() *wireguard.WireGuard })
	if !ok {
		return
	}
	// Connections were blocked or sent directly while WireGuard was not connected.
	i.WireGuard().EventConnected.AddCallback("reset connection verdicts on WireGuard connect", func(*mgr.WorkerCtx, struct{}) (bool, error) {
		resetAllConnectionVerdicts()
		return false, nil
	})
}

func stopDeviceStateWatch() {
	aconn.SetOnDeviceStateChange(nil)
}
