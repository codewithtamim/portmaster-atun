//go:build !android

package firewall

func startDeviceStateWatch() {}

func prepWireGuardWatch() {}

func stopDeviceStateWatch() {}
