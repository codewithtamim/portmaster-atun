//go:build !android

package firewall

import "github.com/safing/portmaster/service/network"

func reevaluateEnded(*network.Connection) bool {
	return false
}
