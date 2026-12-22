//go:build !android

package crew

import "github.com/safing/portmaster/spn/terminal"

const connectQueueSize = terminal.DefaultQueueSize
