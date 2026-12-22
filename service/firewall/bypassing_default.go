//go:build !android

package firewall

import "github.com/safing/portmaster/service/network"

func reportUnblockedSecureDNS(*network.Connection) {}
