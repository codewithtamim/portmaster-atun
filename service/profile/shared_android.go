//go:build android

package profile

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/safing/portmaster/base/config"
	"github.com/safing/portmaster/base/database"
	"github.com/safing/portmaster/base/database/query"
	"github.com/safing/portmaster/base/database/record"
	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/base/utils/aconn"
)

// Keep shared users out of core:profiles/, where all records must be profiles.
const androidSharedUserDBPrefix = "core:android/shared-users/"

// androidSharedUserRecord holds the packages that use a shared profile. Android no
// longer reports a shared user ID when only one of its apps is left.
type androidSharedUserRecord struct {
	record.Base
	sync.Mutex

	UID     int      `json:"uid"`
	Members []string `json:"members"`
}

func unwrapAndroidSharedUser(r record.Record) (*androidSharedUserRecord, error) {
	if !r.IsWrapped() {
		rec, ok := r.(*androidSharedUserRecord)
		if !ok {
			return nil, fmt.Errorf("shared user record is %T", r)
		}
		return rec, nil
	}
	rec := &androidSharedUserRecord{}
	if err := record.Unwrap(r, rec); err != nil {
		return nil, err
	}
	return rec, nil
}

// noteSharedUserMembers adds to the known members, as removed ones may come back.
func noteSharedUserMembers(sharedUserID string, members []string, info *aconn.AppInfo) error {
	key := androidSharedUserDBPrefix + sharedUserID
	next := &androidSharedUserRecord{}
	r, err := profileDB.Get(key)
	switch {
	case err == nil:
		known, err := unwrapAndroidSharedUser(r)
		if err != nil {
			log.Warningf("profile: replacing shared user %s: %s", sharedUserID, err)
			break
		}
		next.UID, next.Members = known.UID, slices.Clone(known.Members)
	case !errors.Is(err, database.ErrNotFound):
		return err
	}

	changed := false
	if info != nil && info.UID != next.UID {
		next.UID = info.UID
		changed = true
	}
	for _, member := range members {
		member = strings.TrimSpace(member)
		if member != "" && !slices.Contains(next.Members, member) {
			next.Members = append(next.Members, member)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	next.SetKey(key)
	return profileDB.Put(next)
}

// sharedUsersOfPackage returns the shared user IDs the package was seen with.
func sharedUsersOfPackage(packageName string, androidUser int) (map[string]*androidSharedUserRecord, error) {
	it, err := profileDB.Query(query.New(androidSharedUserDBPrefix))
	if err != nil {
		return nil, err
	}
	defer it.Cancel()

	found := make(map[string]*androidSharedUserRecord)
	for r := range it.Next {
		sharedUserID := strings.TrimPrefix(r.Key(), androidSharedUserDBPrefix)
		if _, user := SplitAndroidUserIdentity(sharedUserID); user != androidUser {
			continue
		}
		rec, err := unwrapAndroidSharedUser(r)
		if err != nil {
			log.Warningf("profile: failed to load shared user %s: %s", sharedUserID, err)
			continue
		}
		if slices.Contains(rec.Members, packageName) {
			found[sharedUserID] = rec
		}
	}
	return found, it.Err()
}

// SyncSharedAndroidProfile moves the settings between the shared profile and the
// package profiles if the app joined or left a shared user ID. Call it before
// getting the profile of the app.
func SyncSharedAndroidProfile(info *aconn.AppInfo) error {
	if info == nil || info.PackageName == "" {
		return nil
	}
	if info.SharedUserID != "" {
		id := AndroidUserIdentity(info.SharedUserID, info.AndroidUser)
		_, err := EnsureSharedAndroidProfile(id, info.Name(), info.Packages, info)
		return err
	}

	ensureProfileMu.Lock()
	defer ensureProfileMu.Unlock()

	sharedUsers, err := sharedUsersOfPackage(info.PackageName, info.AndroidUser)
	if err != nil {
		return err
	}
	for id, rec := range sharedUsers {
		if err := leaveSharedProfile(id, rec, info); err != nil {
			return fmt.Errorf("leave shared user %s: %w", id, err)
		}
	}
	return nil
}

// leaveSharedProfile copies the shared settings to the package profiles. All members
// get them, as the others may be installed again. The shared profile is then removed,
// as the UI would show it instead of the package profile that is in effect.
func leaveSharedProfile(sharedUserID string, rec *androidSharedUserRecord, info *aconn.AppInfo) error {
	key := androidSharedUserDBPrefix + sharedUserID
	shared, err := findProfileByFingerprint(AndroidSharedUserTagKey, sharedUserID)
	if err != nil {
		return err
	}
	if shared == nil {
		return profileDB.Delete(key)
	}

	inUse := sharedUserInUse(sharedUserID, rec, info)
	leaving := rec.Members
	if inUse {
		leaving = []string{info.PackageName}
	}
	for _, member := range leaving {
		name := member
		if member == info.PackageName {
			name = info.Name()
		}
		if err := copySharedSettings(shared, packageFingerprint(member, info.AndroidUser), name); err != nil {
			return err
		}
	}

	if inUse {
		next := &androidSharedUserRecord{
			UID: rec.UID,
			Members: slices.DeleteFunc(slices.Clone(rec.Members), func(member string) bool {
				return member == info.PackageName
			}),
		}
		next.SetKey(key)
		return profileDB.Put(next)
	}

	if err := shared.delete(); err != nil {
		return err
	}
	log.Infof("profile: %s left shared user %s, app settings moved", info.PackageName, sharedUserID)
	own := packageFingerprint(info.PackageName, info.AndroidUser)
	if p, err := findProfileByFingerprint(own.Key, own.Value); err == nil && p != nil {
		module.EventMigrated.Submit([]string{shared.ScopedID(), p.ScopedID()})
	}
	return profileDB.Delete(key)
}

// sharedUserInUse returns whether other apps still share the user ID. This happens
// if an app was installed again without it and got its own UID.
func sharedUserInUse(sharedUserID string, rec *androidSharedUserRecord, info *aconn.AppInfo) bool {
	if rec.UID <= 0 || rec.UID == info.UID {
		return false
	}
	current, err := appInfoForUID(rec.UID)
	return err == nil && current != nil && current.SharedUserID != "" &&
		AndroidUserIdentity(current.SharedUserID, current.AndroidUser) == sharedUserID
}

func packageFingerprint(packageName string, androidUser int) Fingerprint {
	if androidUser > 0 {
		return tagFingerprint(AndroidUserPackageTagKey, AndroidUserIdentity(packageName, androidUser))
	}
	return tagFingerprint(AndroidPackageTagKey, packageName)
}

// copySharedSettings copies the settings and their signer to a package profile
// that has no settings yet.
func copySharedSettings(shared *Profile, fp Fingerprint, name string) error {
	// Hold the lock, so the settings cannot be reset between the copies.
	androidSignerMu.Lock()
	defer androidSignerMu.Unlock()

	shared.RLock()
	settings := config.Flatten(shared.Config)
	lastEdited := shared.LastEdited
	shared.RUnlock()

	p, err := findProfileByFingerprint(fp.Key, fp.Value)
	if err != nil {
		return err
	}
	if p != nil && len(p.Config) > 0 {
		return nil
	}
	if p == nil {
		p = New(&Profile{
			Source:       SourceLocal,
			Name:         name,
			Fingerprints: []Fingerprint{fp},
		})
	}

	// Save the signer first, so another developer's app never gets the settings.
	signer, err := loadAndroidSigner(androidSignerKey(shared))
	if err != nil {
		return err
	}
	if signer != "" {
		if err := storeAndroidSigner(androidSignerKey(p), signer); err != nil {
			return err
		}
	}
	return replaceSettings(p, config.Expand(settings), lastEdited)
}

func replaceSettings(p *Profile, settings map[string]interface{}, lastEdited int64) error {
	p.Lock()
	p.Config = settings
	p.dataParsed = false
	p.LastEdited = lastEdited
	// Make active profiles reload the settings.
	p.savedInternally = false
	err := p.parseConfig()
	p.Unlock()
	if err != nil {
		return err
	}
	return p.Save()
}

// FindAndroidAppProfile returns the profile of the app, or nil if it has none.
func FindAndroidAppProfile(info *aconn.AppInfo) (*Profile, error) {
	fp := packageFingerprint(info.PackageName, info.AndroidUser)
	if info.SharedUserID != "" {
		fp = tagFingerprint(AndroidSharedUserTagKey, AndroidUserIdentity(info.SharedUserID, info.AndroidUser))
	}
	return findProfileByFingerprint(fp.Key, fp.Value)
}
