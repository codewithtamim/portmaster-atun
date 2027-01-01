//go:build android

package captain

import (
	"sync"
	"time"

	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/service/mgr"
	"github.com/safing/portmaster/spn/docks"
	"github.com/safing/portmaster/spn/navigator"
)

const (
	gossipPauseAfter = time.Minute
	// gossipResubscribeGap is the minimum time between stopping and starting live gossip,
	// as a late stop could otherwise delete the new op.
	gossipResubscribeGap = 5 * time.Second
)

func resubscribeDelay(sinceStop time.Duration) time.Duration {
	if sinceStop >= gossipResubscribeGap {
		return 0
	}
	return gossipResubscribeGap - sinceStop
}

var state struct {
	mu sync.Mutex

	asleep bool
	ticker *mgr.SleepyTicker
	// lastCheck is the time of the last good health check.
	lastCheck time.Time

	pauseTimer  *time.Timer
	resumeTimer *time.Timer
	needResume  bool
	lastStop    time.Time

	// liveCrane is the ID of the crane with live gossip. syncCrane is set to the
	// same ID if the map was also fully queried while live gossip was running.
	liveCrane string
	syncCrane string

	lastSync        time.Time
	lastAsleepQuery time.Time
	queryRunning    bool
}

func (c *Captain) applySleep(enabled bool) {
	state.mu.Lock()
	defer state.mu.Unlock()

	if state.asleep == enabled {
		return
	}
	state.asleep = enabled
	if state.ticker != nil {
		state.ticker.SetSleep(enabled)
		// SetSleep restarts the ticker, so it may never tick if the screen is used often.
		if ready.IsSet() && time.Since(state.lastCheck) >= clientHealthCheckTickDuration {
			triggerClientHealthCheck()
		}
	}

	if enabled {
		if state.pauseTimer == nil && !state.needResume {
			state.pauseTimer = time.AfterFunc(gossipPauseAfter, pauseGossip)
		}
		return
	}
	if state.pauseTimer != nil {
		state.pauseTimer.Stop()
		state.pauseTimer = nil
	}
	scheduleResume()
}

// scheduleResume must be called with the state locked.
func scheduleResume() {
	if !state.asleep && state.needResume && state.resumeTimer == nil {
		state.resumeTimer = time.AfterFunc(resubscribeDelay(time.Since(state.lastStop)), resumeGossip)
	}
}

// registerHealthTicker sets the ticker for applySleep. The SPN may be started
// while the device is already asleep.
func registerHealthTicker(t *mgr.SleepyTicker) {
	state.mu.Lock()
	defer state.mu.Unlock()

	state.ticker = t
	if t != nil && state.asleep {
		t.SetSleep(true)
	}
}

func deferLiveGossip() bool {
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.asleep {
		state.needResume = true
		state.lastStop = time.Time{}
	}
	return state.asleep
}

func noteLiveGossip(craneID string) {
	state.mu.Lock()
	defer state.mu.Unlock()
	state.liveCrane = craneID
	state.syncCrane = ""
	state.needResume = false
}

func homeCrane() *docks.Crane {
	// The map does not exist until the SPN is started for the first time.
	if navigator.Main == nil {
		return nil
	}

	home, _ := navigator.Main.GetHome()
	if home == nil {
		return nil
	}
	return docks.GetAssignedCrane(home.Hub.ID)
}

func pauseGossip() {
	state.mu.Lock()
	state.pauseTimer = nil
	if !state.asleep {
		state.mu.Unlock()
		return
	}
	crane := homeCrane()
	var op *GossipOp
	if crane != nil {
		op = gossipOpFor(crane.ID)
	}
	if op == nil {
		state.mu.Unlock()
		return
	}
	// The map is current, as live gossip was running since the last full query.
	if state.syncCrane == crane.ID && state.liveCrane == crane.ID {
		state.lastSync = time.Now()
	}
	state.liveCrane = ""
	state.syncCrane = ""
	state.needResume = true
	state.lastStop = time.Now()
	state.mu.Unlock()

	log.Infof("spn/captain: stopping live gossip while asleep")
	crane.Controller.StopOperation(op, nil)
}

func resumeGossip() {
	state.mu.Lock()
	state.resumeTimer = nil
	if state.asleep || !state.needResume {
		state.mu.Unlock()
		return
	}
	crane := homeCrane()
	if crane == nil || state.queryRunning || gossipOpFor(crane.ID) != nil {
		state.mu.Unlock()
		return
	}
	state.needResume = false
	queryDue := resubscribeQueryDue(!state.lastSync.IsZero(), time.Since(state.lastSync))
	state.mu.Unlock()

	if _, tErr := NewGossipOp(crane.Controller); tErr != nil {
		log.Warningf("spn/captain: failed to resume live gossip: %s", tErr)
		state.mu.Lock()
		state.needResume = true
		state.mu.Unlock()
		return
	}
	noteLiveGossip(crane.ID)
	log.Infof("spn/captain: resumed live gossip")
	if queryDue {
		startBackgroundGossipQuery(crane)
	}
}
