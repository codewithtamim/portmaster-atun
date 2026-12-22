//go:build android

package interception

import (
	"time"

	"github.com/safing/portmaster/service/firewall/interception/atun"
	"github.com/safing/portmaster/service/mgr"
	"github.com/safing/portmaster/service/network"
	"github.com/safing/portmaster/service/network/packet"
)

func startInterception(packets chan packet.Packet) error {
	err := StartAtunInterception(packets)
	if err != nil {
		return err
	}

	// Collect less often while the device sleeps, as updates are written to the history database.
	module.mgr.Go("atun bandwidth stats monitor", func(wc *mgr.WorkerCtx) error {
		return atun.BandwidthStatsWorker(wc.Ctx(), 1*time.Second, 30*time.Second, BandwidthUpdates)
	})

	return nil
}

func stopInterception() error {
	return StopAtunInterception()
}

// ResetVerdictOfAllConnections resets all connections so they are forced to go through the firewall again.
func ResetVerdictOfAllConnections() error {
	return atun.DeleteAllMarkedConnection()
}

// UpdateVerdictOfConnection closes the flow, as the verdict of an open flow cannot be changed.
func UpdateVerdictOfConnection(conn *network.Connection) error {
	return atun.DeleteMarkedConnection(conn)
}
