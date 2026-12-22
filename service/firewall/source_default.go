//go:build !android

package firewall

import (
	"context"

	"github.com/safing/portmaster/service/network"
	"github.com/safing/portmaster/service/profile"
)

func noteRuleSource(context.Context, *network.Connection, *profile.LayeredProfile) {}
