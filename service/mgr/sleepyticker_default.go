//go:build !android

package mgr

// setSleepPlatform returns false to use the logic of SetSleep.
func setSleepPlatform(*SleepyTicker, bool) bool { return false }
