//go:build android

package mgr

import "time"

// setSleepPlatform replaces the logic of SetSleep, which panics when waking a
// ticker with a sleepDuration and strands waiters when sleep is enabled twice.
func setSleepPlatform(st *SleepyTicker, enabled bool) bool {
	st.sleepMode = enabled
	if enabled {
		if st.sleepDuration > 0 {
			st.ticker.Reset(st.sleepDuration)
		} else if st.sleepChannel == nil {
			st.sleepChannel = make(chan time.Time)
		}
		return true
	}

	st.ticker.Reset(st.normalDuration)
	if st.sleepDuration == 0 && st.sleepChannel != nil {
		close(st.sleepChannel)
		st.sleepChannel = nil
	}
	return true
}
