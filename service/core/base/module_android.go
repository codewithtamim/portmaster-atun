//go:build android

package base

func init() {
	// Unprivileged apps cannot listen on the default port 817.
	DefaultAPIListenAddress = "127.0.0.1:3008"
}
