//go:build android

package docks

import "github.com/safing/portmaster/spn/terminal"

// expansionQueueSize is lower than the terminal default to save memory and to not
// delay DNS and control messages behind bulk data.
const expansionQueueSize = 2048

func adjustExpansionOpts(opts *terminal.TerminalOpts) {
	opts.FlowControlSize = expansionQueueSize
}
