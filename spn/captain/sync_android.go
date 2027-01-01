//go:build android

package captain

import (
	"context"
	"time"

	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/spn/docks"
	"github.com/safing/portmaster/spn/navigator"
	"github.com/safing/portmaster/spn/terminal"
)

const (
	mapFreshFor = time.Hour
	// mapStaleAsleep is the age of the map at which it is refreshed during sleep.
	// It must stay well below the 24 hours that hub keys are renewed in advance.
	mapStaleAsleep    = 6 * time.Hour
	asleepQueryRetry  = 30 * time.Minute
	connectErrorQuiet = 30 * time.Second
)

func planFor(synced bool, sinceSync time.Duration, usable bool) homeGossipPlan {
	switch {
	case synced && sinceSync < mapFreshFor:
		return gossipSkip
	case usable:
		return gossipLater
	default:
		return gossipWait
	}
}

func mapUsable(total, valid int) bool {
	return valid > 0 && valid*2 > total
}

func asleepQueryDue(synced bool, sinceSync time.Duration, attempted bool, sinceAttempt time.Duration) bool {
	if synced && sinceSync < mapStaleAsleep {
		return false
	}
	return !attempted || sinceAttempt >= asleepQueryRetry
}

// resubscribeQueryDue returns whether a full query is needed after resuming live
// gossip, which only delivers new changes.
func resubscribeQueryDue(synced bool, sinceSync time.Duration) bool {
	return !synced || sinceSync >= mapFreshFor
}

func connectErrorCanWait(lastCheck time.Time) bool {
	return !lastCheck.IsZero() && time.Since(lastCheck) < connectErrorQuiet
}

// gossipQuerySucceeded returns whether the hub ended the query. If the connection
// is lost instead, the operation ends locally without an external error.
func gossipQuerySucceeded(err *terminal.Error) bool {
	return err.IsExternal() && (err.Is(terminal.ErrStopping) || err.Is(terminal.ErrExplicitAck))
}

func planHomeGossip() homeGossipPlan {
	total, valid := navigator.Main.KeyStats()
	synced, since := syncAge()
	return planFor(synced, since, mapUsable(total, valid))
}

func startBackgroundGossipQuery(crane *docks.Crane) {
	state.mu.Lock()
	state.queryRunning = true
	state.mu.Unlock()

	if _, tErr := NewGossipQueryOp(crane.Controller); tErr != nil {
		log.Warningf("spn/captain: failed to start background gossip query: %s", tErr)
		state.mu.Lock()
		state.queryRunning = false
		state.mu.Unlock()
	}
}

func noteGossipQueryEnd(t terminal.Terminal, err *terminal.Error) {
	controller, _ := t.(*docks.CraneControllerTerminal)

	state.mu.Lock()
	defer state.mu.Unlock()
	state.queryRunning = false
	if controller == nil || !gossipQuerySucceeded(err) {
		return
	}
	state.lastSync = time.Now()
	// The map stays current while live gossip is running on the same crane.
	if state.liveCrane == controller.Crane.ID {
		state.syncCrane = controller.Crane.ID
	} else {
		state.syncCrane = ""
	}
}

// maintainGossip resumes live gossip if that failed on wake up. During sleep, it
// refreshes the map from time to time instead. It is called after every good health check.
func maintainGossip(crane *docks.Crane) {
	state.mu.Lock()
	state.lastCheck = time.Now()
	scheduleResume()
	due := state.asleep && !state.queryRunning && asleepQueryDue(
		!state.lastSync.IsZero(), time.Since(state.lastSync),
		!state.lastAsleepQuery.IsZero(), time.Since(state.lastAsleepQuery),
	)
	if due {
		state.lastAsleepQuery = time.Now()
	}
	state.mu.Unlock()

	if due {
		log.Infof("spn/captain: refreshing the map while asleep")
		startBackgroundGossipQuery(crane)
	}
}

func resetMapSync() {
	state.mu.Lock()
	defer state.mu.Unlock()

	state.lastSync = time.Time{}
	state.syncCrane = ""
}

func syncAge() (synced bool, since time.Duration) {
	state.mu.Lock()
	defer state.mu.Unlock()
	return !state.lastSync.IsZero(), time.Since(state.lastSync)
}

func waitForGossipQuery(ctx context.Context, gossipQuery *GossipQueryOp) error {
	if gossipQuery == nil {
		return nil
	}
	select {
	case <-gossipQuery.ctx.Done():
	case <-ctx.Done():
		return context.Canceled
	}
	return nil
}
