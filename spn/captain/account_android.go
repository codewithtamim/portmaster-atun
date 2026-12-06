//go:build android

package captain

import "github.com/safing/portmaster/spn/access"

// watchAccountChanges checks the home hub connection as soon as the account
// changes. Without it a sign-out is noticed at the next periodic check, up to
// a minute later, and the open hops keep carrying traffic meanwhile, though
// routing lockdown says it is blocked.
func watchAccountChanges() {
	access.WatchAccount(triggerClientHealthCheck)
}
