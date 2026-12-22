//go:build !android

package firewall

import "github.com/safing/portmaster/service/network"

func unbreakMayLift(*network.Connection) bool { return true }
