//go:build android

package sluice

func init() {
	// Connections are handed to the crew directly from the TUN device.
	EnableListener = false
}
