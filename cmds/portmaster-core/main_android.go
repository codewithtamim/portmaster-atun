//go:build android

package main

import (
	"github.com/spf13/cobra"

	"github.com/safing/portmaster/cmds/cmdbase"
)

func runPlatformSpecifics(cmd *cobra.Command, args []string) {
	if printVersion {
		runFlagCmd(cmdbase.Version, cmd, args)
	}
}
