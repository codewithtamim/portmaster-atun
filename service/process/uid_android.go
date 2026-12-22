//go:build android

package process

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/base/utils/aconn"
	"github.com/safing/portmaster/service/profile"
)

// Errors.
var (
	ErrInvalidUID = errors.New("invalid uid")
	ErrNilProcess = errors.New("process getter returned nil")
)

func getAndroidProcessKey(uid int) string {
	return fmt.Sprintf("uid-%d", uid)
}

// androidAppPIDOffset is the maximum PID, so that no app gets the PID of the Portmaster.
const androidAppPIDOffset = 1 << 22

// pidForUID returns a virtual PID, as Android does not expose the PIDs of other apps.
func pidForUID(uid int) int {
	if uid == ownUID {
		return os.Getpid()
	}
	if uid < 0 {
		return uid
	}
	return uid + androidAppPIDOffset
}

// GetProcessWithProfileByUID returns the process, including the profile.
// Always returns valid data.
// Errors are logged and returned for information or special handling purposes.
func GetProcessWithProfileByUID(ctx context.Context, uid int) (process *Process, err error) {
	if !enableProcessDetection() {
		log.Tracer(ctx).Tracef("process: process detection disabled")
		return GetUnidentifiedProcess(ctx), nil
	}

	process, err = GetOrFindProcessByUID(ctx, uid)
	if err != nil {
		log.Tracer(ctx).Debugf("process: failed to find process with UID: %s", err)
		return GetUnidentifiedProcess(ctx), err
	}

	changed, err := process.GetProfile(ctx)
	if err != nil {
		log.Tracer(ctx).Errorf("process: failed to get profile for process %s: %s", process, err)
	}

	if changed {
		checkAndroidSigner(ctx, process)
		process.Save()
	}

	return process, err
}

// GetOrFindProcessByUID returns the process for the app with the given UID.
func GetOrFindProcessByUID(ctx context.Context, uid int) (*Process, error) {
	log.Tracer(ctx).Tracef("process: getting process for UID %d", uid)

	switch uid {
	case UnidentifiedProcessID:
		return GetUnidentifiedProcess(ctx), nil
	case UnsolicitedProcessID:
		return GetUnsolicitedProcess(ctx), nil
	case UndefinedProcessID:
		return GetUnidentifiedProcess(ctx), nil
	}
	if uid < 0 {
		return nil, fmt.Errorf("%w: %d", ErrInvalidUID, uid)
	}

	key := getAndroidProcessKey(uid)

	// Load process and make sure it is only loaded once.
	p, err, _ := getProcessSingleInflight.Do(key, func() (interface{}, error) {
		return loadProcessByUID(ctx, key, uid)
	})
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, ErrNilProcess
	}

	return p.(*Process), nil // nolint:forcetypeassert // Can only be a *Process.
}

func loadProcessByUID(ctx context.Context, key string, uid int) (*Process, error) {
	if process, ok := GetProcessFromStorage(key); ok {
		return refreshAndroidIdentity(ctx, process), nil
	}

	info, err := aconn.GetAppInfo(uid)
	if err != nil {
		if !IsAndroidSystemUID(uid) {
			return nil, fmt.Errorf("failed to get app info for uid %d: %w", uid, err)
		}
		info = androidSystemAppInfo(uid)
	}

	process := newAndroidProcess(uid, key, info, time.Now().Unix())
	if len(process.Tags) > 0 {
		log.Tracer(ctx).Debugf("profile: added tags: %+v", process.Tags)
	}

	attachSharedProfile(info)
	bindAndroidProfile(ctx, process)
	process.Save()
	return process, nil
}

// bindAndroidProfile must be called before saving the process, as connections could
// otherwise use the settings of a previous app.
func bindAndroidProfile(ctx context.Context, p *Process) {
	if _, err := p.GetProfile(ctx); err != nil {
		log.Tracer(ctx).Errorf("process: failed to get profile for process %s: %s", p, err)
		return
	}
	checkAndroidSigner(ctx, p)
}

func newAndroidProcess(uid int, key string, info *aconn.AppInfo, firstSeen int64) *Process {
	process := &Process{
		Pid:       pidForUID(uid),
		ParentPid: UndefinedProcessID,
		LeaderPid: UndefinedProcessID,

		UserID:   uid,
		UserName: info.PackageName,

		Name:     info.Name(),
		Path:     androidIdentityPath(info),
		ExecName: info.PackageName,

		FirstSeen:  firstSeen,
		processKey: key,
	}
	process.addTags()
	return process
}

func androidSystemAppInfo(uid int) *aconn.AppInfo {
	return &aconn.AppInfo{
		UID:       uid,
		Label:     fmt.Sprintf("Android system (uid %d)", uid),
		SystemApp: true,
		// Use one path for all, as they share a profile that is updated when it changes.
		SourceDir: "android.uid.system",
	}
}

func appPath(info *aconn.AppInfo) string {
	if info.SourceDir != "" {
		return info.SourceDir
	}
	return info.PackageName
}

// androidIdentityPath avoids the APK path of a single app if multiple apps share the UID.
func androidIdentityPath(info *aconn.AppInfo) string {
	if info != nil && info.SharedUserID != "" {
		return info.SharedUserID
	}
	return appPath(info)
}

// refreshAndroidIdentity never changes p, as connections read its profile without locking.
func refreshAndroidIdentity(ctx context.Context, p *Process) *Process {
	if p.UserID < 0 {
		return p
	}
	info, err := aconn.GetAppInfo(p.UserID)
	if (err != nil || info == nil) && IsAndroidSystemUID(p.UserID) {
		return p
	}
	if err != nil || info == nil {
		// The UID could belong to another app by now.
		log.Tracer(ctx).Debugf("process: dropping stored app for uid %d: %v", p.UserID, err)
		p.Delete()
		return GetUnidentifiedProcess(ctx)
	}

	p.Lock()
	shared, _ := p.GetTag(profile.AndroidSharedUserTagKey)
	signer, _ := p.GetTag(profile.AndroidSignerTagKey)
	unchanged := androidIdentityUnchanged(p.Name, p.Path, shared.Value, signer.Value, info)
	firstSeen := p.FirstSeen
	p.Unlock()
	if unchanged {
		return p
	}

	// Save replaces p in the process storage, as both share the key.
	fresh := newAndroidProcess(p.UserID, p.processKey, info, firstSeen)
	attachSharedProfile(info)
	bindAndroidProfile(ctx, fresh)
	fresh.Save()
	return fresh
}

func androidIdentityUnchanged(name, path, sharedTag, signerTag string, info *aconn.AppInfo) bool {
	wantShared := ""
	if info.SharedUserID != "" {
		wantShared = profile.AndroidUserIdentity(info.SharedUserID, info.AndroidUser)
	}
	return name == info.Name() &&
		path == androidIdentityPath(info) &&
		sharedTag == wantShared &&
		signerTag == info.Signer
}

// checkAndroidSigner resets the profile if the app is now signed by a different developer.
func checkAndroidSigner(ctx context.Context, p *Process) {
	if !p.hasIdentifiedOwner() || p.getSpecialProfileID() != "" {
		return
	}
	local := p.Profile().LocalProfile()
	if local == nil {
		return
	}
	info, err := aconn.GetAppInfo(p.UserID)
	if err != nil {
		return
	}
	if err := profile.CleanAndroidProfileName(local); err != nil {
		log.Tracer(ctx).Warningf("process: failed to clean profile name of %s: %s", p, err)
	}
	reset, err := profile.CheckAndroidSigner(local, info)
	if err != nil {
		log.Tracer(ctx).Warningf("process: signer check for %s: %s", p, err)
	}
	if !reset {
		return
	}
	if err := p.RefetchProfile(ctx); err != nil {
		log.Tracer(ctx).Warningf("process: failed to rebind profile of %s: %s", p, err)
	}
}

// sharedProfileReady holds the shared user IDs that already have a profile.
var sharedProfileReady sync.Map

func attachSharedProfile(info *aconn.AppInfo) {
	if info == nil || info.SharedUserID == "" {
		return
	}
	id := profile.AndroidUserIdentity(info.SharedUserID, info.AndroidUser)
	if _, loaded := sharedProfileReady.LoadOrStore(id, struct{}{}); loaded {
		return
	}
	if _, err := profile.EnsureSharedAndroidProfile(id, info.Name(), info.Packages); err != nil {
		sharedProfileReady.Delete(id)
		log.Warningf("profile: shared identity %s: %s", id, err)
	}
}
