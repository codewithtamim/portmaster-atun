// Package anotif delivers warnings to the Android app, which shows them instead
// of the notifications module.
package anotif

// Listener receives warnings. An empty title and message retracts the warning.
type Listener interface {
	OnNotification(eventID string, title string, message string)
}
