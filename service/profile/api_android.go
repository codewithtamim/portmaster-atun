//go:build android

package profile

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/safing/portmaster/base/api"
	"github.com/safing/portmaster/base/config"
	"github.com/safing/portmaster/base/database"
	"github.com/safing/portmaster/base/database/query"
	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/base/utils/aconn"
	"github.com/safing/portmaster/service/intel/filterlists"
)

const (
	profilesAPIPath     = "profiles"
	profileAPIPath      = "profiles/{source}/{id}"
	profileDeletePath   = "profiles/{source}/{id}/delete"
	profilesEnsurePath  = "profiles/ensure"
	historySettingsPath = "history/settings"
	devicePolicyPath    = "device-policy"

	globalConfigProfileID = "global-config"
)

var (
	ensureProfileMu = sync.Mutex{}

	errProfileSourceAndID  = errors.New("source and id are required")
	errPackageNameRequired = errors.New("packageName is required")
	errBadDefaultAction    = errors.New("defaultAction must be permit or block")
	errDeleteGlobalConfig  = errors.New("cannot delete global-config")
)

// Snapshot is the API representation of a profile.
type Snapshot struct {
	Source              string   `json:"source"`
	ID                  string   `json:"id"`
	Name                string   `json:"name"`
	Description         string   `json:"description"`
	Internal            bool     `json:"internal"`
	PackageName         string   `json:"packageName"`
	SharedUserID        string   `json:"sharedUserId,omitempty"`
	AndroidUser         int      `json:"androidUser,omitempty"`
	BlockInternet       bool     `json:"blockInternet"`
	BlockInternetSet    bool     `json:"blockInternetSet"`
	BlockOnMobile       bool     `json:"blockOnMobile"`
	BlockOnMobileSet    bool     `json:"blockOnMobileSet"`
	BlockOnLock         bool     `json:"blockOnLock"`
	BlockOnLockSet      bool     `json:"blockOnLockSet"`
	BlockOnWifi         bool     `json:"blockOnWifi"`
	BlockOnWifiSet      bool     `json:"blockOnWifiSet"`
	Endpoints           []string `json:"endpoints"`
	Lists               []string `json:"lists"`
	DefaultAction       string   `json:"defaultAction"`
	DefaultActionSet    bool     `json:"defaultActionSet"`
	UseSPN              bool     `json:"useSpn"`
	UseSPNSet           bool     `json:"useSpnSet"`
	RoutingAlgorithm    string   `json:"routingAlgorithm"`
	RoutingAlgorithmSet bool     `json:"routingAlgorithmSet"`
}

// ListSnapshot is the API representation of all local profiles.
type ListSnapshot struct {
	Profiles []Snapshot `json:"profiles"`
}

type profilePutBody struct {
	Reset     bool                   `json:"reset"`
	Config    map[string]interface{} `json:"config"`
	ClearKeys []string               `json:"clearKeys"`
}

type profileEnsureBody struct {
	PackageName  string   `json:"packageName"`
	Name         string   `json:"name"`
	SharedUserID string   `json:"sharedUserId"`
	Members      []string `json:"members"`
	// UID is optional. If set, the signer of the app is checked too.
	UID int `json:"uid"`
}

// HistorySettingsSnapshot is the API representation of the history settings.
type HistorySettingsSnapshot struct {
	Enable bool `json:"enable"`
}

type historySettingsBody struct {
	Enable *bool `json:"enable"`
}

// DevicePolicySnapshot is the API representation of the device policy.
type DevicePolicySnapshot struct {
	DefaultAction   string   `json:"defaultAction"`
	BlockOnMobile   bool     `json:"blockOnMobile"`
	BlockOnLock     bool     `json:"blockOnLock"`
	GlobalEndpoints []string `json:"globalEndpoints"`
}

type devicePolicyBody struct {
	DefaultAction   *string  `json:"defaultAction"`
	BlockOnMobile   *bool    `json:"blockOnMobile"`
	BlockOnLock     *bool    `json:"blockOnLock"`
	GlobalEndpoints []string `json:"globalEndpoints"`
}

func registerProfileAPIEndpoints() error {
	if err := api.RegisterEndpoint(api.Endpoint{
		Name:        "App profiles",
		Description: "GET local and special app profiles with their config overlay.",
		Path:        profilesAPIPath,
		Read:        api.PermitUser,
		ReadMethod:  http.MethodGet,
		StructFunc:  handleProfileList,
	}); err != nil {
		return err
	}

	if err := api.RegisterEndpoint(api.Endpoint{
		Name:        "App profile",
		Description: "GET one profile or PUT its overlay.",
		Path:        profileAPIPath,
		Read:        api.PermitUser,
		ReadMethod:  http.MethodGet,
		Write:       api.PermitUser,
		WriteMethod: http.MethodPut,
		StructFunc:  handleProfile,
	}); err != nil {
		return err
	}

	if err := api.RegisterEndpoint(api.Endpoint{
		Name:        "Delete app profile",
		Description: "DELETE one profile.",
		Path:        profileDeletePath,
		Write:       api.PermitUser,
		WriteMethod: http.MethodDelete,
		StructFunc:  handleDeleteProfile,
	}); err != nil {
		return err
	}

	if err := api.RegisterEndpoint(api.Endpoint{
		Name:        "Ensure Android app profile",
		Description: "POST packageName to find or create a local profile with the android-package fingerprint.",
		Path:        profilesEnsurePath,
		Write:       api.PermitUser,
		WriteMethod: http.MethodPost,
		StructFunc:  handleEnsureProfile,
	}); err != nil {
		return err
	}

	if err := api.RegisterEndpoint(api.Endpoint{
		Name:        "History settings",
		Description: "GET/PUT history/enable.",
		Path:        historySettingsPath,
		Read:        api.PermitUser,
		ReadMethod:  http.MethodGet,
		Write:       api.PermitUser,
		WriteMethod: http.MethodPut,
		StructFunc:  handleHistorySettings,
	}); err != nil {
		return err
	}

	return api.RegisterEndpoint(api.Endpoint{
		Name:        "Device policy",
		Description: "GET/PUT defaultAction, block-on-mobile, block-on-lock, and global endpoints.",
		Path:        devicePolicyPath,
		Read:        api.PermitUser,
		ReadMethod:  http.MethodGet,
		Write:       api.PermitUser,
		WriteMethod: http.MethodPut,
		StructFunc:  handleDevicePolicy,
	})
}

func handleProfileList(_ *api.Request) (interface{}, error) {
	profiles, err := listSnapshots()
	if err != nil {
		return nil, err
	}
	return ListSnapshot{Profiles: profiles}, nil
}

func handleProfile(ar *api.Request) (interface{}, error) {
	source := ProfileSource(ar.URLVars["source"])
	id := ar.URLVars["id"]
	if source == "" || id == "" {
		return nil, api.ErrorWithStatus(errProfileSourceAndID, http.StatusBadRequest)
	}

	switch ar.Method {
	case http.MethodPut, http.MethodPost:
		return putProfile(source, id, ar)
	default:
		snap, err := getSnapshot(source, id)
		if err != nil {
			return nil, err
		}
		return snap, nil
	}
}

func handleDeleteProfile(ar *api.Request) (interface{}, error) {
	source := ProfileSource(ar.URLVars["source"])
	id := ar.URLVars["id"]
	if source == "" || id == "" {
		return nil, api.ErrorWithStatus(errProfileSourceAndID, http.StatusBadRequest)
	}
	return deleteProfileByID(source, id)
}

func handleEnsureProfile(ar *api.Request) (interface{}, error) {
	var body profileEnsureBody
	if len(ar.InputData) > 0 {
		if err := json.Unmarshal(ar.InputData, &body); err != nil {
			return nil, api.ErrorWithStatus(err, http.StatusBadRequest)
		}
	}
	packageName := strings.TrimSpace(body.PackageName)
	if packageName == "" {
		return nil, api.ErrorWithStatus(errPackageNameRequired, http.StatusBadRequest)
	}
	// Names come from app labels, which the apps choose.
	name := aconn.SafeLabel(body.Name)
	sharedUserID := strings.TrimSpace(body.SharedUserID)
	if sharedUserID != "" {
		return EnsureSharedAndroidProfile(sharedUserID, name, body.Members)
	}
	snapshot, err := ensureAndroidPackageProfile(packageName, name)
	if err != nil {
		return snapshot, err
	}
	if body.UID > 0 {
		checkSignerForPackage(packageName, body.UID)
		// The check may have reset the settings.
		return getSnapshot(ProfileSource(snapshot.Source), snapshot.ID)
	}
	return snapshot, nil
}

func handleHistorySettings(ar *api.Request) (interface{}, error) {
	if ar.Method == http.MethodPut || ar.Method == http.MethodPost {
		var body historySettingsBody
		if len(ar.InputData) > 0 {
			if err := json.Unmarshal(ar.InputData, &body); err != nil {
				return nil, api.ErrorWithStatus(err, http.StatusBadRequest)
			}
		}
		if body.Enable != nil {
			if err := config.SetConfigOption(CfgOptionEnableHistoryKey, *body.Enable); err != nil {
				return nil, err
			}
		}
	}
	return currentHistorySettings(), nil
}

func handleDevicePolicy(ar *api.Request) (interface{}, error) {
	if ar.Method == http.MethodPut || ar.Method == http.MethodPost {
		var body devicePolicyBody
		if len(ar.InputData) > 0 {
			if err := json.Unmarshal(ar.InputData, &body); err != nil {
				return nil, api.ErrorWithStatus(err, http.StatusBadRequest)
			}
		}
		if body.DefaultAction != nil {
			action := *body.DefaultAction
			if action != DefaultActionPermitValue && action != DefaultActionBlockValue {
				return nil, api.ErrorWithStatus(errBadDefaultAction, http.StatusBadRequest)
			}
			if err := config.SetConfigOption(CfgOptionDefaultActionKey, action); err != nil {
				return nil, err
			}
		}
		if body.BlockOnMobile != nil {
			if err := config.SetConfigOption(CfgOptionBlockOnMobileKey, *body.BlockOnMobile); err != nil {
				return nil, err
			}
		}
		if body.BlockOnLock != nil {
			if err := config.SetConfigOption(CfgOptionBlockOnLockKey, *body.BlockOnLock); err != nil {
				return nil, err
			}
		}
		if body.GlobalEndpoints != nil {
			if err := config.SetConfigOption(CfgOptionEndpointsKey, body.GlobalEndpoints); err != nil {
				return nil, err
			}
		}
	}
	return currentDevicePolicy(), nil
}

func currentHistorySettings() HistorySettingsSnapshot {
	return HistorySettingsSnapshot{
		Enable: config.GetAsBool(CfgOptionEnableHistoryKey, true)(),
	}
}

func currentDevicePolicy() DevicePolicySnapshot {
	endpoints := config.GetAsStringArray(CfgOptionEndpointsKey, []string{})()
	if endpoints == nil {
		endpoints = []string{}
	}
	return DevicePolicySnapshot{
		DefaultAction:   config.GetAsString(CfgOptionDefaultActionKey, DefaultActionPermitValue)(),
		BlockOnMobile:   config.GetAsBool(CfgOptionBlockOnMobileKey, false)(),
		BlockOnLock:     config.GetAsBool(CfgOptionBlockOnLockKey, false)(),
		GlobalEndpoints: endpoints,
	}
}

// eachLocalProfile calls fn for every local profile until fn returns false.
// Internal profiles and profiles that fail to load are skipped.
func eachLocalProfile(fn func(*Profile) bool) error {
	it, err := profileDB.Query(query.New(ProfilesDBPath))
	if err != nil {
		log.Warningf("profile: failed to list profiles: %s", err)
		return err
	}
	defer it.Cancel()

	for r := range it.Next {
		if r.Meta() != nil && r.Meta().IsDeleted() {
			continue
		}
		p, err := EnsureProfile(r)
		if err != nil {
			log.Warningf("profile: failed to load profile %s: %s", r.DatabaseKey(), err)
			continue
		}
		if p.Source != SourceLocal || p.Internal {
			continue
		}
		if !fn(p) {
			return nil
		}
	}
	return it.Err()
}

func listSnapshots() ([]Snapshot, error) {
	out := make([]Snapshot, 0, 16)
	err := eachLocalProfile(func(p *Profile) bool {
		out = append(out, snapshotFromProfile(p))
		return true
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func getSnapshot(source ProfileSource, id string) (Snapshot, error) {
	p, err := getProfile(MakeScopedID(source, id))
	if err != nil {
		if errors.Is(err, database.ErrNotFound) {
			return Snapshot{}, api.ErrorWithStatus(err, http.StatusNotFound)
		}
		return Snapshot{}, err
	}
	return snapshotFromProfile(p), nil
}

func putProfile(source ProfileSource, id string, ar *api.Request) (interface{}, error) {
	if source == SourceSpecial && id == globalConfigProfileID {
		return putGlobalConfigProfile(ar)
	}

	// Every request edits its own copy of the profile, so concurrent requests
	// would overwrite each other's changes.
	ensureProfileMu.Lock()
	defer ensureProfileMu.Unlock()

	p, err := getProfile(MakeScopedID(source, id))
	if err != nil {
		if errors.Is(err, database.ErrNotFound) {
			return nil, api.ErrorWithStatus(err, http.StatusNotFound)
		}
		return nil, err
	}

	var body profilePutBody
	if len(ar.InputData) > 0 {
		if err := json.Unmarshal(ar.InputData, &body); err != nil {
			return nil, api.ErrorWithStatus(err, http.StatusBadRequest)
		}
	}
	flat := flattenIncomingConfig(body.Config)
	if err := checkStringLists(flat); err != nil {
		return nil, err
	}

	p.Lock()
	if p.Config == nil || body.Reset {
		p.Config = make(map[string]interface{})
	}
	for _, key := range body.ClearKeys {
		deleteHierarchicalKey(p.Config, key)
	}
	for key, value := range flat {
		if value == nil {
			deleteHierarchicalKey(p.Config, key)
			continue
		}
		if key == CfgOptionFilterListsKey {
			value = filterListsWithUnbreak(value)
		}
		config.PutValueIntoHierarchicalConfig(p.Config, key, value)
	}
	p.dataParsed = false
	p.LastEdited = time.Now().Unix()
	p.savedInternally = false
	if err := p.parseConfig(); err != nil {
		p.Unlock()
		return nil, err
	}
	p.Unlock()

	if err := p.Save(); err != nil {
		return nil, err
	}
	return snapshotFromProfile(p), nil
}

func putGlobalConfigProfile(ar *api.Request) (interface{}, error) {
	var body profilePutBody
	if len(ar.InputData) > 0 {
		if err := json.Unmarshal(ar.InputData, &body); err != nil {
			return nil, api.ErrorWithStatus(err, http.StatusBadRequest)
		}
	}
	flat := flattenIncomingConfig(body.Config)
	if err := checkStringLists(flat); err != nil {
		return nil, err
	}
	if v, ok := flat[CfgOptionEndpointsKey]; ok {
		if err := config.SetConfigOption(CfgOptionEndpointsKey, asStringSlice(v)); err != nil {
			return nil, err
		}
	}
	if v, ok := flat[CfgOptionFilterListsKey]; ok {
		if err := config.SetConfigOption(CfgOptionFilterListsKey, filterListsWithUnbreak(v)); err != nil {
			return nil, err
		}
	}
	if v, ok := flat[CfgOptionDefaultActionKey]; ok {
		if s, ok := v.(string); ok {
			if err := config.SetConfigOption(CfgOptionDefaultActionKey, s); err != nil {
				return nil, err
			}
		}
	}
	return getSnapshot(SourceSpecial, globalConfigProfileID)
}

func deleteProfileByID(source ProfileSource, id string) (interface{}, error) {
	if source == SourceSpecial && id == globalConfigProfileID {
		return nil, api.ErrorWithStatus(errDeleteGlobalConfig, http.StatusBadRequest)
	}

	// A concurrent edit would save the deleted profile again.
	ensureProfileMu.Lock()
	defer ensureProfileMu.Unlock()

	p, err := getProfile(MakeScopedID(source, id))
	if err != nil {
		if errors.Is(err, database.ErrNotFound) {
			return nil, api.ErrorWithStatus(err, http.StatusNotFound)
		}
		return nil, err
	}
	if err := p.delete(); err != nil {
		return nil, err
	}
	return map[string]string{"status": "deleted"}, nil
}

func snapshotFromProfile(p *Profile) Snapshot {
	p.RLock()
	defer p.RUnlock()

	flat := map[string]interface{}{}
	if p.Config != nil {
		flat = config.Flatten(p.Config)
	}

	blockInternet, blockInternetSet := overlayBool(flat, CfgOptionBlockScopeInternetKey)
	blockOnMobile, blockOnMobileSet := overlayBool(flat, CfgOptionBlockOnMobileKey)
	blockOnLock, blockOnLockSet := overlayBool(flat, CfgOptionBlockOnLockKey)
	blockOnWifi, blockOnWifiSet := overlayBool(flat, CfgOptionBlockOnWifiKey)
	useSPN, useSPNSet := overlayBool(flat, CfgOptionUseSPNKey)
	routing, routingSet := overlayString(flat, CfgOptionRoutingAlgorithmKey)
	defaultAction, defaultActionSet := overlayString(flat, CfgOptionDefaultActionKey)

	if !blockInternetSet {
		blockInternet = config.GetAsBool(CfgOptionBlockScopeInternetKey, false)()
	}
	if !blockOnMobileSet {
		blockOnMobile = config.GetAsBool(CfgOptionBlockOnMobileKey, false)()
	}
	if !blockOnLockSet {
		blockOnLock = config.GetAsBool(CfgOptionBlockOnLockKey, false)()
	}
	if !blockOnWifiSet {
		blockOnWifi = config.GetAsBool(CfgOptionBlockOnWifiKey, false)()
	}
	if !useSPNSet {
		useSPN = config.GetAsBool(CfgOptionUseSPNKey, true)()
	}
	if !routingSet {
		routing = config.GetAsString(CfgOptionRoutingAlgorithmKey, DefaultRoutingProfileID)()
	}
	if !defaultActionSet {
		defaultAction = config.GetAsString(CfgOptionDefaultActionKey, DefaultActionPermitValue)()
	}

	endpoints := overlayStringSlice(flat, CfgOptionEndpointsKey)
	if endpoints == nil {
		endpoints = []string{}
	}
	lists := overlayStringSlice(flat, CfgOptionFilterListsKey)
	if lists == nil {
		lists = []string{}
	}

	packageName := fingerprintValue(p.Fingerprints, AndroidPackageTagKey)
	sharedUserID, androidUser := SplitAndroidUserIdentity(fingerprintValue(p.Fingerprints, AndroidSharedUserTagKey))
	if packageName == "" {
		if v := fingerprintValue(p.Fingerprints, AndroidUserPackageTagKey); v != "" {
			packageName, androidUser = SplitAndroidUserIdentity(v)
		}
	}

	return Snapshot{
		Source:              string(p.Source),
		ID:                  p.ID,
		Name:                p.Name,
		Description:         p.Description,
		Internal:            p.Internal,
		PackageName:         packageName,
		SharedUserID:        sharedUserID,
		AndroidUser:         androidUser,
		BlockInternet:       blockInternet,
		BlockInternetSet:    blockInternetSet,
		BlockOnMobile:       blockOnMobile,
		BlockOnMobileSet:    blockOnMobileSet,
		BlockOnLock:         blockOnLock,
		BlockOnLockSet:      blockOnLockSet,
		BlockOnWifi:         blockOnWifi,
		BlockOnWifiSet:      blockOnWifiSet,
		Endpoints:           endpoints,
		Lists:               lists,
		DefaultAction:       defaultAction,
		DefaultActionSet:    defaultActionSet,
		UseSPN:              useSPN,
		UseSPNSet:           useSPNSet,
		RoutingAlgorithm:    routing,
		RoutingAlgorithmSet: routingSet,
	}
}

func fingerprintValue(prints []Fingerprint, key string) string {
	for _, fp := range prints {
		if fp.Type == FingerprintTypeTagID && fp.Key == key {
			return fp.Value
		}
	}
	return ""
}

// EnsureSharedAndroidProfile returns the profile of the given sharedUserId and
// creates it from the profiles of its member packages, if needed.
func EnsureSharedAndroidProfile(sharedUserID, name string, members []string) (Snapshot, error) {
	ensureProfileMu.Lock()
	defer ensureProfileMu.Unlock()

	existing, err := findProfileByFingerprint(AndroidSharedUserTagKey, sharedUserID)
	if err != nil {
		return Snapshot{}, err
	}
	if existing == nil {
		display := name
		if display == "" {
			display = sharedUserID
		}
		existing = New(&Profile{
			Source:              SourceLocal,
			Name:                display,
			Fingerprints:        []Fingerprint{tagFingerprint(AndroidSharedUserTagKey, sharedUserID)},
			UsePresentationPath: false,
		})
		if err := existing.Save(); err != nil {
			return Snapshot{}, err
		}
	} else if err := renameProfile(existing, name); err != nil {
		return Snapshot{}, err
	}
	// The member profiles belong to the main user, so clones must not take them.
	if _, user := SplitAndroidUserIdentity(sharedUserID); user == 0 {
		wanted := memberSet(members)
		if err := adoptMemberOverlay(existing, wanted); err != nil {
			return Snapshot{}, err
		}
		dropMemberPackageProfiles(existing, wanted)
	}
	return snapshotFromProfile(existing), nil
}

func renameProfile(p *Profile, name string) error {
	if p == nil || name == "" || p.Name == name {
		return nil
	}
	p.Lock()
	p.Name = name
	p.Unlock()
	return p.Save()
}

func memberSet(members []string) map[string]struct{} {
	wanted := make(map[string]struct{}, len(members))
	for _, member := range members {
		member = strings.TrimSpace(member)
		if member != "" {
			wanted[member] = struct{}{}
		}
	}
	return wanted
}

// adoptMemberOverlay copies the settings of a member profile to the shared
// profile, if it has none yet. Members that block the Internet take precedence.
func adoptMemberOverlay(shared *Profile, wanted map[string]struct{}) error {
	shared.RLock()
	empty := len(shared.Config) == 0
	shared.RUnlock()
	if !empty {
		return nil
	}
	if len(wanted) == 0 {
		return nil
	}
	var chosen map[string]interface{}
	profiles, err := listLocalProfiles()
	if err != nil {
		return err
	}
	for _, p := range profiles {
		if p.ScopedID() == shared.ScopedID() {
			continue
		}
		pkg := fingerprintValue(p.Fingerprints, AndroidPackageTagKey)
		if _, ok := wanted[pkg]; !ok {
			continue
		}
		p.RLock()
		if len(p.Config) == 0 {
			p.RUnlock()
			continue
		}
		copied := make(map[string]interface{}, len(p.Config))
		for k, v := range p.Config {
			copied[k] = v
		}
		p.RUnlock()
		flat := config.Flatten(copied)
		if blocked, _ := flat[CfgOptionBlockScopeInternetKey].(bool); blocked {
			chosen = copied
			break
		}
		if chosen == nil {
			chosen = copied
		}
	}
	if chosen == nil {
		return nil
	}
	shared.Lock()
	shared.Config = chosen
	shared.dataParsed = false
	shared.LastEdited = time.Now().Unix()
	// Make active profiles reload the adopted settings.
	shared.savedInternally = false
	err = shared.parseConfig()
	shared.Unlock()
	if err != nil {
		return err
	}
	return shared.Save()
}

func dropMemberPackageProfiles(shared *Profile, wanted map[string]struct{}) {
	profiles, err := listLocalProfiles()
	if err != nil {
		log.Warningf("profile: failed to drop per-package profiles of %s: %s", shared.ScopedID(), err)
		return
	}
	for _, p := range profiles {
		if p.ScopedID() == shared.ScopedID() {
			continue
		}
		if fingerprintValue(p.Fingerprints, AndroidSharedUserTagKey) != "" {
			continue
		}
		if !profileIsSharedMember(p, wanted) {
			continue
		}
		if err := p.delete(); err != nil {
			log.Warningf("profile: failed to drop per-package profile %s: %s", p.ScopedID(), err)
		}
	}
}

func tagFingerprint(key, value string) Fingerprint {
	return Fingerprint{
		Type:      FingerprintTypeTagID,
		Key:       key,
		Operation: FingerprintOperationEqualsID,
		Value:     value,
	}
}

// findProfileByFingerprint returns nil if there is no such profile. Do not create
// one on error, as it could overwrite the existing one.
func findProfileByFingerprint(key, value string) (*Profile, error) {
	if key == "" || value == "" {
		return nil, nil //nolint:nilnil // No profile is not an error.
	}

	// Try the derived ID first to avoid loading all profiles.
	id := DeriveProfileID([]Fingerprint{tagFingerprint(key, value)})
	p, err := getProfile(MakeScopedID(SourceLocal, id))
	switch {
	case err == nil:
		if fingerprintValue(p.Fingerprints, key) == value {
			return p, nil
		}
	case !errors.Is(err, database.ErrNotFound):
		return nil, fmt.Errorf("failed to look up profile for %s: %w", value, err)
	}

	// Profiles with additional fingerprints have a different ID.
	var found *Profile
	err = eachLocalProfile(func(p *Profile) bool {
		if fingerprintValue(p.Fingerprints, key) == value {
			found = p
			return false
		}
		return true
	})
	if err != nil {
		return nil, fmt.Errorf("failed to look up profile for %s: %w", value, err)
	}
	return found, nil
}

func listLocalProfiles() ([]*Profile, error) {
	var out []*Profile
	err := eachLocalProfile(func(p *Profile) bool {
		out = append(out, p)
		return true
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func ensureAndroidPackageProfile(packageName, name string) (Snapshot, error) {
	ensureProfileMu.Lock()
	defer ensureProfileMu.Unlock()

	existing, err := findProfileByAndroidPackage(packageName)
	if err != nil {
		return Snapshot{}, err
	}
	if existing != nil {
		return snapshotFromProfile(existing), nil
	}

	display := name
	if display == "" {
		display = packageName
	}
	profile := New(&Profile{
		Source:              SourceLocal,
		Name:                display,
		Fingerprints:        []Fingerprint{tagFingerprint(AndroidPackageTagKey, packageName)},
		UsePresentationPath: false,
	})
	if err := profile.Save(); err != nil {
		return Snapshot{}, err
	}
	return snapshotFromProfile(profile), nil
}

func findProfileByAndroidPackage(packageName string) (*Profile, error) {
	return findProfileByFingerprint(AndroidPackageTagKey, packageName)
}

// ResetAllLocalOverlays clears the settings of all local profiles.
func ResetAllLocalOverlays() error {
	ensureProfileMu.Lock()
	defer ensureProfileMu.Unlock()

	var resetErr error
	err := eachLocalProfile(func(p *Profile) bool {
		p.Lock()
		p.Config = make(map[string]interface{})
		p.dataParsed = false
		p.LastEdited = time.Now().Unix()
		p.savedInternally = false
		parseErr := p.parseConfig()
		p.Unlock()
		if parseErr != nil {
			resetErr = parseErr
			return false
		}
		if err := p.Save(); err != nil {
			resetErr = err
			return false
		}
		return true
	})
	if err != nil {
		return err
	}
	return resetErr
}

func flattenIncomingConfig(in map[string]interface{}) map[string]interface{} {
	if in == nil {
		return map[string]interface{}{}
	}
	out := make(map[string]interface{}, len(in))
	for key, value := range in {
		if strings.Contains(key, "/") {
			out[key] = value
			continue
		}
		if nested, ok := value.(map[string]interface{}); ok {
			for nestedKey, nestedVal := range config.Flatten(map[string]interface{}{key: nested}) {
				out[nestedKey] = nestedVal
			}
			continue
		}
		out[key] = value
	}
	return out
}

func overlayBool(flat map[string]interface{}, key string) (bool, bool) {
	v, ok := flat[key]
	if !ok || v == nil {
		return false, false
	}
	b, ok := v.(bool)
	if !ok {
		return false, false
	}
	return b, true
}

func overlayString(flat map[string]interface{}, key string) (string, bool) {
	v, ok := flat[key]
	if !ok || v == nil {
		return "", false
	}
	s, ok := v.(string)
	if !ok {
		return "", false
	}
	return s, true
}

func overlayStringSlice(flat map[string]interface{}, key string) []string {
	v, ok := flat[key]
	if !ok || v == nil {
		return nil
	}
	return asStringSlice(v)
}

// filterListsWithUnbreak adds the unbreak list to the given filter lists.
// An empty selection disables all filter lists and stays empty.
func filterListsWithUnbreak(v interface{}) []string {
	ids := asStringSlice(v)
	if len(ids) == 0 {
		return ids
	}
	return filterlists.EnsureUnbreak(ids)
}

// checkStringLists returns an error if a list setting has the wrong type, as
// asStringSlice would silently turn it into an empty list.
func checkStringLists(flat map[string]interface{}) error {
	for _, key := range []string{CfgOptionEndpointsKey, CfgOptionFilterListsKey} {
		if v, ok := flat[key]; ok && !isStringList(v) {
			return api.ErrorWithStatus(fmt.Errorf("%s must be a list of strings", key), http.StatusBadRequest)
		}
	}
	return nil
}

func isStringList(v interface{}) bool {
	switch t := v.(type) {
	case nil, []string:
		return true
	case []interface{}:
		for _, item := range t {
			if _, ok := item.(string); !ok {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func asStringSlice(v interface{}) []string {
	switch t := v.(type) {
	case []string:
		return t
	case []interface{}:
		out := make([]string, 0, len(t))
		for _, item := range t {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	default:
		return []string{}
	}
}

func deleteHierarchicalKey(cfg map[string]interface{}, key string) {
	if cfg == nil || key == "" {
		return
	}
	parts := strings.Split(key, "/")
	if len(parts) == 1 {
		delete(cfg, key)
		return
	}
	sub := cfg
	for i, part := range parts {
		if i == len(parts)-1 {
			delete(sub, part)
			return
		}
		next, ok := sub[part].(map[string]interface{})
		if !ok {
			return
		}
		sub = next
	}
}

func profileIsSharedMember(p *Profile, wanted map[string]struct{}) bool {
	if p == nil {
		return false
	}
	// A cloned app shares the APK path with the original, but not its profile.
	if fingerprintValue(p.Fingerprints, AndroidUserPackageTagKey) != "" {
		return false
	}
	pkg := fingerprintValue(p.Fingerprints, AndroidPackageTagKey)
	if _, ok := wanted[pkg]; ok {
		return true
	}
	path := p.LinkedPath + "\n" + p.PresentationPath
	for member := range wanted {
		if member == "" {
			continue
		}
		if strings.Contains(path, "/"+member+"-") || strings.Contains(path, "/"+member+"/") {
			return true
		}
	}
	return false
}
