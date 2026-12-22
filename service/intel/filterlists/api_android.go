//go:build android

package filterlists

import (
	"encoding/json"
	"net/http"

	"github.com/safing/portmaster/base/api"
	"github.com/safing/portmaster/base/config"
)

// Keep in sync with service/profile/config.go and index.go. Importing profile
// here would create an import cycle.
const (
	filterListsAPIPath      = "filterlists"
	cfgOptionFilterListsKey = "filter/lists"
	unbreakCategoryID       = "UNBREAK"
)

var defaultFilterListsValue = []string{"TRAC", "MAL", "BAD", "UNBREAK"}

// Snapshot is the filter list state returned by the API.
type Snapshot struct {
	Version         string     `json:"version"`
	LastUpdatedUnix int64      `json:"lastUpdatedUnix"`
	Selected        []string   `json:"selected"`
	Categories      []Category `json:"categories"`
	Sources         []Source   `json:"sources"`
	// BuiltIn is set while the lists bundled with the app are in use.
	// LastUpdatedUnix is then the time they were copied, not downloaded.
	BuiltIn bool `json:"builtIn,omitempty"`
	// PublishedUnix is when the installed lists were released. Zero if unknown.
	PublishedUnix int64 `json:"publishedUnix,omitempty"`
}

type selectionBody struct {
	Selected []string `json:"selected"`
}

func startPlatform() error {
	updater := module.instance.IntelUpdates()
	updater.SetFilterListsReadyCheck(isLoaded)
	updater.SetFilterListsLastUpdatedCheck(getCacheLastUpdatedUnix)

	return registerAPIEndpoints()
}

func registerAPIEndpoints() error {
	return api.RegisterEndpoint(api.Endpoint{
		Name:        "Filter Lists",
		Description: "GET the filter-list catalog and selection, PUT selected IDs.",
		Path:        filterListsAPIPath,
		Read:        api.PermitUser,
		ReadMethod:  http.MethodGet,
		Write:       api.PermitUser,
		WriteMethod: http.MethodPut,
		StructFunc:  handleFilterLists,
	})
}

func handleFilterLists(ar *api.Request) (any, error) {
	if ar.Method == http.MethodPut || ar.Method == http.MethodPost {
		return putFilterLists(ar)
	}
	return currentSnapshot(), nil
}

func putFilterLists(ar *api.Request) (any, error) {
	var body selectionBody
	if len(ar.InputData) > 0 {
		if err := json.Unmarshal(ar.InputData, &body); err != nil {
			return nil, api.ErrorWithStatus(err, http.StatusBadRequest)
		}
	}
	selected := EnsureUnbreak(body.Selected)
	if err := config.SetConfigOption(cfgOptionFilterListsKey, selected); err != nil {
		return nil, err
	}
	return currentSnapshot(), nil
}

func currentSnapshot() Snapshot {
	selected := config.GetAsStringArray(cfgOptionFilterListsKey, defaultFilterListsValue)()
	if selected == nil {
		selected = []string{}
	}

	snap := Snapshot{
		Selected:        selected,
		LastUpdatedUnix: snapshotLastUpdatedUnix(),
		Categories:      []Category{},
		Sources:         []Source{},
	}

	updater := module.instance.IntelUpdates()
	snap.BuiltIn = updater.BuiltInListsInUse()
	if published := updater.InstalledPublished(); !published.IsZero() {
		snap.PublishedUnix = published.Unix()
	}

	if ver, err := getCacheDatabaseVersion(); err == nil {
		snap.Version = ver.String()
	}

	index, err := getListIndexFromCache()
	if err != nil {
		return snap
	}

	index.RLock()
	defer index.RUnlock()
	snap.Categories = append([]Category(nil), index.Categories...)
	snap.Sources = append([]Source(nil), index.Sources...)
	if snap.Version == "" {
		snap.Version = index.Version
	}
	return snap
}

func snapshotLastUpdatedUnix() int64 {
	updated := getCacheLastUpdatedUnix()
	if updated > 0 {
		return updated
	}
	verRecord, err := loadCacheVersionRecord()
	if err != nil || verRecord.Meta() == nil {
		return 0
	}
	return verRecord.Meta().Modified
}

// EnsureUnbreak removes empty and duplicate IDs and adds the unbreak category,
// which is not a user choice.
func EnsureUnbreak(ids []string) []string {
	out := make([]string, 0, len(ids)+1)
	seen := make(map[string]struct{}, len(ids)+1)
	for _, id := range ids {
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	if _, ok := seen[unbreakCategoryID]; !ok {
		out = append(out, unbreakCategoryID)
	}
	return out
}

// CacheVersion returns the version of the applied filter lists and when they
// were last updated. Both are empty if the cache is not ready yet.
func CacheVersion() (version string, lastUpdatedUnix int64) {
	lastUpdatedUnix = getCacheLastUpdatedUnix()
	ver, err := getCacheDatabaseVersion()
	if err == nil {
		version = ver.String()
	}
	return
}

func getCacheLastUpdatedUnix() int64 {
	verRecord, err := loadCacheVersionRecord()
	if err != nil {
		return 0
	}
	return verRecord.LastUpdatedUnix
}
