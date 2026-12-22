//go:build !android

package captain

import "github.com/safing/portmaster/service/mgr"

func (c *Captain) applySleep(enabled bool) {
	if c.healthCheckTicker != nil {
		c.healthCheckTicker.SetSleep(enabled)
	}
}

func registerHealthTicker(_ *mgr.SleepyTicker) {}

func deferLiveGossip() bool { return false }

func noteLiveGossip(_ string) {}
