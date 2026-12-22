//go:build android

package aconn

import "sync/atomic"

var deviceStateHandler atomic.Pointer[func()]

// SetOnDeviceStateChange sets the callback for when the device state changes. Nil removes it.
func SetOnDeviceStateChange(fn func()) {
	deviceStateHandler.Store(&fn)
}

func notifyDeviceStateChange() {
	if fn := deviceStateHandler.Load(); fn != nil && *fn != nil {
		(*fn)()
	}
}
