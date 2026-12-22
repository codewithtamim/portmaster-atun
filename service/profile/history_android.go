//go:build android

package profile

import "github.com/safing/portmaster/base/config"

// applyPlatformHistoryDefault enables the history by default on Android.
func applyPlatformHistoryDefault() error {
	return config.SetDefaultConfigOption(CfgOptionEnableHistoryKey, true)
}
