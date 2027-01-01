//go:build android

package anotif

import (
	"sync"

	"github.com/safing/portmaster/base/utils"
)

var (
	callbackMu sync.Mutex
	listener   Listener
	delivered  = map[string]struct{}{}
)

// RegisterListener sets the listener for warnings. Nil removes it.
func RegisterListener(l Listener) {
	callbackMu.Lock()
	defer callbackMu.Unlock()
	if utils.IsNilCallback(l) {
		listener = nil
		return
	}
	listener = l
}

// Handles returns whether warnings are delivered with this package.
func Handles() bool { return true }

// AlreadyDelivered returns whether the warning was delivered and not yet retracted.
func AlreadyDelivered(eventID string) bool {
	callbackMu.Lock()
	defer callbackMu.Unlock()
	_, ok := delivered[eventID]
	return ok
}

// Deliver sends a warning to the listener, but only once until it is retracted.
// It returns false if there is no listener.
func Deliver(eventID, title, message string) bool {
	callbackMu.Lock()
	l := listener
	if utils.IsNilCallback(l) {
		callbackMu.Unlock()
		return false
	}
	if _, ok := delivered[eventID]; ok {
		callbackMu.Unlock()
		return true
	}
	delivered[eventID] = struct{}{}
	callbackMu.Unlock()
	l.OnNotification(eventID, title, message)
	return true
}

// Retract tells the listener that the warning is gone. It may then be delivered again.
func Retract(eventID string) {
	callbackMu.Lock()
	l := listener
	delete(delivered, eventID)
	callbackMu.Unlock()
	if utils.IsNilCallback(l) {
		return
	}
	l.OnNotification(eventID, "", "")
}
