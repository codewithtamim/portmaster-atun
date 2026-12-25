//go:build android

package base

func init() {
	// Unprivileged apps cannot listen on the default port 817. The API picks a free port.
	DefaultAPIListenAddress = "127.0.0.1:0"
}
