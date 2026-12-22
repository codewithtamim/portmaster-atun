//go:build android

package firewall

import (
	"context"

	"github.com/safing/portmaster/service/network"
	"github.com/safing/portmaster/service/profile"
)

func noteRuleSource(ctx context.Context, conn *network.Connection, p *profile.LayeredProfile) {
	// The verdict only refers to the first profile layer that has any rules.
	conn.Reason.Profile = p.EndpointRuleSource(ctx, conn.Entity, conn.Inbound)
}
