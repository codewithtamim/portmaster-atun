//go:build !android

package firewall

import "github.com/safing/portmaster/service/network"

func preAuthOwnerMatches(*network.Connection) bool {
	return true
}
