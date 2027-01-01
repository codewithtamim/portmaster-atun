//go:build android

package service

// stopInterceptionGroup stops interception, which is not part of the service group.
func stopInterceptionGroup(i *Instance) {
	if i == nil || i.serviceGroupInterception == nil {
		return
	}
	tunLock.Lock()
	defer tunLock.Unlock()

	_ = i.stopTunLocked()
}
