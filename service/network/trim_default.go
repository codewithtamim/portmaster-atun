//go:build !android

package network

import "time"

const cleanerSleepTickDuration = 0

func trimEndedConnections(time.Time) {}
