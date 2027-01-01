//go:build !android

package captain

import (
	"context"
	"time"

	"github.com/safing/portmaster/spn/docks"
	"github.com/safing/portmaster/spn/terminal"
)

func planHomeGossip() homeGossipPlan { return gossipWait }

func startBackgroundGossipQuery(_ *docks.Crane) {}

func noteGossipQueryEnd(_ terminal.Terminal, _ *terminal.Error) {}

func maintainGossip(_ *docks.Crane) {}

func resetMapSync() {}

func connectErrorCanWait(_ time.Time) bool { return false }

func waitForGossipQuery(ctx context.Context, gossipQuery *GossipQueryOp) error {
	select {
	case <-gossipQuery.ctx.Done():
	case <-ctx.Done():
		return context.Canceled
	}
	return nil
}
