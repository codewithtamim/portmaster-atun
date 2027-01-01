//go:build android

package database

// startedWhileWaiting returns the controller if another caller started it while
// waiting for controllersLock, as the storage must not be opened twice.
func startedWhileWaiting(name string) (*Controller, bool) {
	controller, ok := controllers[name]
	return controller, ok
}
