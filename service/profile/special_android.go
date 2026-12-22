//go:build android

package profile

import (
	"errors"

	"github.com/safing/portmaster/base/database"
	"github.com/safing/portmaster/base/log"
)

// ensurePlatformProfiles creates the profile for unidentified connections, so
// that users can configure it before the first such connection.
func ensurePlatformProfiles() {
	_, err := getProfile(MakeScopedID(SourceLocal, UnidentifiedProfileID))
	switch {
	case err == nil:
		return
	case !errors.Is(err, database.ErrNotFound):
		log.Warningf("profile: failed to look up the unidentified profile: %s", err)
		return
	}

	profile := createSpecialProfile(UnidentifiedProfileID, "")
	updateSpecialProfileMetadata(profile, "")
	if err := profile.Save(); err != nil {
		log.Warningf("profile: failed to create the unidentified profile: %s", err)
	}
}
