//go:build android

package aconn

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/base/utils"
)

const (
	protocolTCP = 6
	protocolUDP = 17
)

var (
	ErrNoResolver          = errors.New("connection owner resolver not registered")
	ErrNoAppInfoProvider   = errors.New("app info provider not registered")
	ErrUnknownOwner        = errors.New("connection owner unknown")
	ErrUnknownApp          = errors.New("app unknown")
	ErrUnsupportedProtocol = errors.New("protocol not supported by the connection owner lookup")
	ErrInvalidAddress      = errors.New("invalid address")
)

var (
	resolver        atomic.Pointer[OwnerResolver]
	appInfoProvider atomic.Pointer[AppInfoProvider]
	appInfoChanged  atomic.Pointer[func(uid int)]
)

// RegisterOwnerResolver sets the connection owner resolver. Nil removes it.
func RegisterOwnerResolver(r OwnerResolver) {
	if utils.IsNilCallback(r) {
		resolver.Store(nil)
		return
	}
	resolver.Store(&r)
}

// RegisterAppInfoProvider sets the app info provider and clears the cache. Nil removes it.
func RegisterAppInfoProvider(p AppInfoProvider) {
	if utils.IsNilCallback(p) {
		appInfoProvider.Store(nil)
	} else {
		appInfoProvider.Store(&p)
	}
	InvalidateAppInfo(UnknownUID)
}

// SetOnAppInfoChanged sets the callback for installed, updated and removed apps. It must not block.
func SetOnAppInfoChanged(fn func(uid int)) {
	appInfoChanged.Store(&fn)
}

// LookupUID returns the owner of a TCP or UDP connection. The local address is the one of the app.
func LookupUID(protocol uint8, localIP net.IP, localPort uint16, remoteIP net.IP, remotePort uint16) (int, error) {
	switch protocol {
	case protocolTCP, protocolUDP:
	default:
		return UnknownUID, fmt.Errorf("%w: %d", ErrUnsupportedProtocol, protocol)
	}

	if len(localIP) == 0 || len(remoteIP) == 0 {
		return UnknownUID, ErrInvalidAddress
	}

	r := resolver.Load()
	if r == nil {
		return UnknownUID, ErrNoResolver
	}

	uid := (*r).GetConnectionOwnerUid(
		int32(protocol),
		localIP.String(), int32(localPort),
		remoteIP.String(), int32(remotePort),
	)
	if uid < 0 {
		return UnknownUID, ErrUnknownOwner
	}

	return int(uid), nil
}

// App infos are cached, as every lookup is a JNI call. Changes are announced
// with InvalidateAppInfo, the TTLs only cover for missed ones.
const (
	appInfoTTL     = 10 * time.Minute
	appInfoMissTTL = 30 * time.Second
)

type appInfoEntry struct {
	info    *AppInfo
	err     error
	expires time.Time
}

var (
	appInfoCacheMu sync.Mutex
	appInfoCache   = make(map[int]appInfoEntry)
	appInfoFetch   singleflight.Group

	// appInfoGeneration is increased with every invalidation, so that results
	// of lookups that started before are not cached or shared.
	appInfoGeneration uint64
)

// GetAppInfo returns the app that owns the UID. The returned info must not be modified.
func GetAppInfo(uid int) (*AppInfo, error) {
	if uid < 0 {
		return nil, ErrUnknownApp
	}

	appInfoCacheMu.Lock()
	entry, ok := appInfoCache[uid]
	generation := appInfoGeneration
	appInfoCacheMu.Unlock()
	if ok && time.Now().Before(entry.expires) {
		return entry.info, entry.err
	}

	info, err, _ := appInfoFetch.Do(fmt.Sprintf("%d/%d", generation, uid), func() (any, error) {
		return fetchAppInfo(uid, generation)
	})
	if err != nil {
		return nil, err
	}
	return info.(*AppInfo), nil //nolint:forcetypeassert // Always an *AppInfo.
}

// InvalidateAppInfo removes the UID from the cache and calls the registered
// callback. A negative UID clears the whole cache without calling it.
func InvalidateAppInfo(uid int) {
	appInfoCacheMu.Lock()
	appInfoGeneration++
	if uid < 0 {
		clear(appInfoCache)
		appInfoCacheMu.Unlock()
		return
	}
	delete(appInfoCache, uid)
	appInfoCacheMu.Unlock()

	if fn := appInfoChanged.Load(); fn != nil && *fn != nil {
		(*fn)(uid)
	}
}

func cacheAppInfo(uid int, generation uint64, info *AppInfo, err error, ttl time.Duration) {
	appInfoCacheMu.Lock()
	defer appInfoCacheMu.Unlock()
	if generation != appInfoGeneration {
		return
	}
	appInfoCache[uid] = appInfoEntry{info: info, err: err, expires: time.Now().Add(ttl)}
}

func fetchAppInfo(uid int, generation uint64) (*AppInfo, error) {
	p := appInfoProvider.Load()
	if p == nil {
		return nil, ErrNoAppInfoProvider
	}

	jsonStr := (*p).GetAppInfoJSON(int32(uid))
	if strings.TrimSpace(jsonStr) == "" {
		err := fmt.Errorf("%w: uid %d", ErrUnknownApp, uid)
		cacheAppInfo(uid, generation, nil, err, appInfoMissTTL)
		return nil, err
	}

	info := &AppInfo{}
	if err := json.Unmarshal([]byte(jsonStr), info); err != nil {
		log.Warningf("aconn: failed to parse app info for uid %d: %s", uid, err)
		return nil, fmt.Errorf("parse app info for uid %d: %w", uid, err)
	}

	info.UID = uid

	if info.PackageName == "" {
		err := fmt.Errorf("%w: uid %d has no package name", ErrUnknownApp, uid)
		cacheAppInfo(uid, generation, nil, err, appInfoMissTTL)
		return nil, err
	}

	cacheAppInfo(uid, generation, info, nil, appInfoTTL)
	return info, nil
}
