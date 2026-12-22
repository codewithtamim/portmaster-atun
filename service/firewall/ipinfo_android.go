//go:build android

package firewall

import "github.com/safing/portmaster/service/profile"

func sharesIPInfoGlobally(profileID string) bool {
	// The system may resolve domains on behalf of an app.
	return profileID == profile.SystemProfileID
}
