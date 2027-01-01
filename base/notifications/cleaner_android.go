//go:build android

package notifications

import "time"

// cleanerInterval defines how often expired notifications are removed.
// It is longer on Android in order to save battery.
const cleanerInterval = 30 * time.Second
