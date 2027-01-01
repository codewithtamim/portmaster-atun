//go:build android

package compat

// selfcheckSupported returns false, as Android apps cannot open raw sockets.
func selfcheckSupported() bool {
	return false
}
