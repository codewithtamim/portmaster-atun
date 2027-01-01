//go:build !android

package access

func spnWanted(enabled bool) bool { return enabled }

func ensureSPNState(wanted bool) {
	if wanted {
		module.mgr.Go("ensure SPN is started", module.instance.SPNGroup().EnsureStartedWorker)
	} else {
		module.mgr.Go("ensure SPN is stopped", module.instance.SPNGroup().EnsureStoppedWorker)
	}
}
