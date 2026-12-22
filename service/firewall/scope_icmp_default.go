//go:build !android

package firewall

import "github.com/safing/portmaster/service/network"

func skipUnattributedICMPScope(*network.Connection) bool {
	return false
}
