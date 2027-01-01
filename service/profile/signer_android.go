//go:build android

package profile

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/safing/portmaster/base/database"
	"github.com/safing/portmaster/base/database/record"
	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/base/utils/aconn"
	"github.com/safing/portmaster/service/mgr"
)

// Keep signers out of core:profiles/, where all records must be profiles.
const androidSignerDBPrefix = "core:android/app-signers/"

// SignerChangedWarning is the profile warning for apps with a changed signer.
const SignerChangedWarning = "This app is now signed by a different developer than before. Its app settings were reset."

// androidSignerRecord holds the signer that the settings of a profile belong to.
type androidSignerRecord struct {
	record.Base
	sync.Mutex

	Signer string `json:"signer"`
}

func androidSignerKey(p *Profile) string {
	return androidSignerDBPrefix + p.ScopedID()
}

// Swappable in tests.
var (
	loadAndroidSigner  = loadAndroidSignerFromDB
	storeAndroidSigner = storeAndroidSignerInDB
	saveResetProfile   = (*Profile).Save
)

func loadAndroidSignerFromDB(key string) (string, error) {
	r, err := profileDB.Get(key)
	if err != nil {
		if errors.Is(err, database.ErrNotFound) {
			return "", nil
		}
		return "", err
	}
	rec := &androidSignerRecord{}
	if r.IsWrapped() {
		if err := record.Unwrap(r, rec); err != nil {
			return "", err
		}
	} else if typed, ok := r.(*androidSignerRecord); ok {
		rec = typed
	} else {
		return "", fmt.Errorf("signer record is %T", r)
	}
	return rec.Signer, nil
}

func storeAndroidSignerInDB(key, signer string) error {
	rec := &androidSignerRecord{Signer: signer}
	rec.SetKey(key)
	return profileDB.Put(rec)
}

var androidSignerMu sync.Mutex

// CheckAndroidSigner resets the settings of the profile if the app is now signed by
// a different developer, and returns whether it did so. Rotated keys are accepted.
func CheckAndroidSigner(p *Profile, info *aconn.AppInfo) (reset bool, err error) {
	if p == nil || info == nil || info.Signer == "" || p.Source != SourceLocal || isSpecialProfileID(p.ID) {
		return false, nil
	}
	current := strings.ToLower(info.Signer)
	key := androidSignerKey(p)

	androidSignerMu.Lock()
	defer androidSignerMu.Unlock()

	stored, err := loadAndroidSigner(key)
	if err != nil {
		return false, fmt.Errorf("load signer of %s: %w", p.ScopedID(), err)
	}
	if stored == current {
		return false, nil
	}
	if stored != "" && !info.SignedBySameDeveloper(stored) {
		if err := resetAppSettings(p); err != nil {
			return false, err
		}
		reset = true
		log.Warningf("profile: %s is now signed by a different developer, app settings reset", p.ScopedID())
	}
	if err := storeAndroidSigner(key, current); err != nil {
		return reset, fmt.Errorf("store signer of %s: %w", p.ScopedID(), err)
	}
	return reset, nil
}

func resetAppSettings(p *Profile) error {
	p.Lock()
	if len(p.Config) == 0 {
		p.Unlock()
		return nil
	}
	p.Config = make(map[string]interface{})
	p.dataParsed = false
	p.LastEdited = time.Now().Unix()
	p.Warning = SignerChangedWarning
	p.WarningLastUpdated = time.Now()
	// Outdate the active profile, which may be another copy that still holds the
	// settings of the previous app.
	p.savedInternally = false
	err := p.parseConfig()
	p.Unlock()
	if err != nil {
		return err
	}
	return saveResetProfile(p)
}

// CleanAndroidProfileName removes unsafe characters from the name of the profile.
func CleanAndroidProfileName(p *Profile) error {
	if p == nil || p.Source != SourceLocal || isSpecialProfileID(p.ID) {
		return nil
	}
	p.RLock()
	name := p.Name
	p.RUnlock()
	clean := aconn.SafeLabel(name)
	if clean == name || clean == "" {
		return nil
	}
	return renameProfile(p, clean)
}

// Swappable in tests.
var (
	appInfoForUID        = aconn.GetAppInfo
	profileForPackage    = findProfileByAndroidPackage
	createPackageProfile = ensureAndroidPackageProfile
)

func init() {
	aconn.SetOnAppInfoChanged(func(uid int) {
		if module == nil {
			// Not started yet, the first connection will check the signer.
			return
		}
		module.mgr.Go("check app signer", func(*mgr.WorkerCtx) error {
			checkSignerOnInstall(uid)
			return nil
		})
	})
}

// checkSignerOnInstall checks the signer of an installed or updated app before
// its first connection. Clones and shared user IDs are checked when connecting, but
// their settings follow a changed shared user ID right away.
func checkSignerOnInstall(uid int) {
	info, err := appInfoForUID(uid)
	if err != nil || info == nil || info.PackageName == "" {
		return
	}
	if err := SyncSharedAndroidProfile(info); err != nil {
		log.Warningf("profile: shared user of %s: %s", info.PackageName, err)
		return
	}
	if info.SharedUserID != "" || info.AndroidUser != 0 {
		return
	}
	// Create a missing profile to have a signer before the user changes settings.
	existing, err := profileForPackage(info.PackageName)
	if err != nil {
		log.Warningf("profile: signer check for %s: %s", info.PackageName, err)
		return
	}
	if existing == nil {
		if _, err := createPackageProfile(info.PackageName, aconn.SafeLabel(info.Label)); err != nil {
			log.Warningf("profile: failed to create profile for %s at install: %s", info.PackageName, err)
			return
		}
	}
	checkSigner(info)
}

// checkSignerForPackage checks the signer if the UID belongs to the package.
// This covers apps that were installed before the Portmaster.
func checkSignerForPackage(packageName string, uid int) {
	info, err := appInfoForUID(uid)
	if err != nil || info == nil || info.PackageName != packageName || info.SharedUserID != "" || info.AndroidUser != 0 {
		return
	}
	if err := SyncSharedAndroidProfile(info); err != nil {
		log.Warningf("profile: shared user of %s: %s", packageName, err)
		return
	}
	checkSigner(info)
}

func checkSigner(info *aconn.AppInfo) {
	// Hold the lock until saved, so a concurrent edit cannot undo the reset.
	ensureProfileMu.Lock()
	defer ensureProfileMu.Unlock()

	p, err := profileForPackage(info.PackageName)
	if err != nil {
		log.Warningf("profile: signer check for %s: %s", info.PackageName, err)
		return
	}
	if p == nil {
		return
	}
	if _, err := CheckAndroidSigner(p, info); err != nil {
		log.Warningf("profile: signer check for %s: %s", p.ScopedID(), err)
	}
}
