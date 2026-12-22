//go:build !android

package anotif

// RegisterListener is a no-op off Android.
func RegisterListener(_ Listener) {}

// Handles always returns false off Android.
func Handles() bool { return false }

// AlreadyDelivered always returns false off Android.
func AlreadyDelivered(_ string) bool { return false }

// Deliver always returns false off Android.
func Deliver(_, _, _ string) bool { return false }

// Retract is a no-op off Android.
func Retract(_ string) {}
