//go:build !android

package netenv

func ApplyAndroidCaptive(_ bool, _ string) {}

func registerCaptivePortalAPI() error { return nil }
