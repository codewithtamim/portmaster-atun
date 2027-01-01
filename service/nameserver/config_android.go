//go:build android

package nameserver

func applyPlatformNameserverDefault() {
	// Apps cannot bind to port 53, so let the system pick a port.
	defaultNameserverAddress = "127.0.0.1:0"
}
