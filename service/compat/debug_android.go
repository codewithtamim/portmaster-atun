//go:build android

package compat

import "github.com/safing/portmaster/base/utils/debug"

// AddToDebugInfo does nothing on Android.
func AddToDebugInfo(_ *debug.Info) {}
