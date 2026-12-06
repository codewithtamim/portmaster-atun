//go:build !android

package access

// spnWanted keeps the upstream behavior: the SPN runs whenever it is enabled.
func spnWanted(enabled bool) bool { return enabled }

// ensureSPNState starts or stops the SPN group, each in its own worker, as upstream does.
func ensureSPNState(wanted bool) {
	if wanted {
		module.mgr.Go("ensure SPN is started", module.instance.SPNGroup().EnsureStartedWorker)
	} else {
		module.mgr.Go("ensure SPN is stopped", module.instance.SPNGroup().EnsureStoppedWorker)
	}
}
