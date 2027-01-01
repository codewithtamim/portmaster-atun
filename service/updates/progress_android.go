//go:build android

package updates

import (
	"errors"
	"io"
	"os"
	"sync/atomic"
	"syscall"
)

// Progress states of an intel update.
const (
	ProgressIdle = "idle"
	// ProgressChecking is set until the first artifact is downloaded.
	ProgressChecking         = "checking"
	ProgressDownloading      = "downloading"
	ProgressFailed           = "failed"
	ProgressReady            = "ready"
	ProgressStorage          = "storage"
	ProgressAwaitingApproval = "awaiting-approval"
	// ProgressRebuilding is set while the filter lists are imported into the cache.
	ProgressRebuilding = "rebuilding"

	intelUpdaterName = "Portmaster Intel"
)

// progressTracker holds the state of intel downloads.
type progressTracker struct {
	progressState               atomic.Value // string, one of the Progress* states
	stagedState                 atomic.Value // string, set by setStagedState until it is shown
	downloadedBytes             atomic.Int64
	totalBytes                  atomic.Int64
	totalStaged                 atomic.Bool  // totalBytes was set by stageIntelForApproval
	stagedSizes                 atomic.Value // map[string]int64, each staged artifact's size by checksum
	requiredBytes               atomic.Int64
	importRequiredBytes         atomic.Int64 // set while an import waits for free storage
	cacheLoadedBytes            atomic.Int64
	cacheTotalBytes             atomic.Int64
	cacheActive                 atomic.Bool
	filterListsReadyCheck       atomic.Value // func() bool
	filterListsLastUpdatedCheck atomic.Value // func() int64
	forcePending                atomic.Bool  // a user's update request is in progress
	attemptsFinished            atomic.Int64
	// listChecksAtBegin is the value of listChecksFinished when the attempt began.
	listChecksFinished atomic.Int64
	listChecksAtBegin  atomic.Int64
	// repairing is set from the start of a repair until the filter lists are loaded.
	repairing atomic.Bool
	// backgroundCheckFailures counts consecutive failures.
	backgroundCheckFailures atomic.Int32
	// approvedRetryDelay is the last retry delay in nanoseconds.
	approvedRetryDelay atomic.Int64
	// geoIPRequested is set if GeoIP was requested during another download.
	geoIPRequested atomic.Bool
}

// Progress is the status of the intel download.
type Progress struct {
	State            string `json:"state"`
	DownloadedBytes  int64  `json:"downloadedBytes"`
	TotalBytes       int64  `json:"totalBytes"`
	FilterListsReady bool   `json:"filterListsReady"`
	LastUpdatedUnix  int64  `json:"lastUpdatedUnix"`
	// RequiredBytes is the needed disk space, if State is storage or awaiting-approval.
	RequiredBytes int64 `json:"requiredBytes"`
	// AvailableBytes is the free disk space, if State is storage.
	AvailableBytes int64 `json:"availableBytes,omitempty"`
	Metered        bool  `json:"metered,omitempty"`
	// CacheLoadedBytes and CacheTotalBytes are the progress of the filter list import.
	CacheLoadedBytes int64 `json:"cacheLoadedBytes,omitempty"`
	CacheTotalBytes  int64 `json:"cacheTotalBytes,omitempty"`
	// AttemptsFinished lets clients detect when an attempt has ended.
	AttemptsFinished int64 `json:"attemptsFinished"`
	// Repairing is set while corrupted files are repaired and filtering may be incomplete.
	Repairing bool `json:"repairing,omitempty"`
	// FirstDownload is set until the first intel download has finished.
	FirstDownload bool `json:"firstDownload,omitempty"`
	// GeoIPInstalled is unset while the SPN has no location data to find a server with.
	GeoIPInstalled bool `json:"geoIPInstalled"`
}

// SetFilterListsReadyCheck sets the function that returns whether the filter lists are loaded.
func (u *Updater) SetFilterListsReadyCheck(fn func() bool) {
	u.filterListsReadyCheck.Store(fn)
}

// SetFilterListsLastUpdatedCheck sets the function that returns when the filter lists were updated.
func (u *Updater) SetFilterListsLastUpdatedCheck(fn func() int64) {
	u.filterListsLastUpdatedCheck.Store(fn)
}

// Progress returns the current status of the intel download.
func (u *Updater) Progress() Progress {
	state, _ := u.progressState.Load().(string)
	if state == "" {
		state = ProgressIdle
	}
	ready := false
	if fn, ok := u.filterListsReadyCheck.Load().(func() bool); ok && fn != nil {
		ready = fn()
	}
	var lastUpdated int64
	if fn, ok := u.filterListsLastUpdatedCheck.Load().(func() int64); ok && fn != nil {
		lastUpdated = fn()
	}
	if ready && state != ProgressChecking && state != ProgressDownloading && state != ProgressRebuilding {
		u.repairing.Store(false)
	}
	required := u.requiredBytes.Load()
	if need := u.importRequiredBytes.Load(); need > 0 && state != ProgressChecking && state != ProgressDownloading {
		state = ProgressStorage
		required = need
	}
	var available int64
	if state == ProgressStorage {
		available, _ = availableDiskBytes(u.cfg.Directory)
	}
	return Progress{
		State:            state,
		DownloadedBytes:  u.downloadedBytes.Load(),
		TotalBytes:       u.totalBytes.Load(),
		FilterListsReady: ready,
		LastUpdatedUnix:  lastUpdated,
		RequiredBytes:    required,
		AvailableBytes:   available,
		Metered:          intelProgressMetered(),
		CacheLoadedBytes: u.cacheLoadedBytes.Load(),
		CacheTotalBytes:  u.cacheTotalBytes.Load(),
		AttemptsFinished: u.attemptsFinished.Load(),
		Repairing:        u.repairing.Load(),
		FirstDownload:    u.BuiltInListsInUse(),
		GeoIPInstalled:   u.geoIPInstalled(true),
	}
}

// beginProgress resets the progress for a new attempt, but keeps the total the user approved.
func (u *Updater) beginProgress() {
	u.downloadedBytes.Store(0)
	if !u.totalStaged.Load() {
		u.totalBytes.Store(0)
	}
	u.requiredBytes.Store(0)
	u.listChecksAtBegin.Store(u.listChecksFinished.Load())
	u.stagedState.Store("")
	u.progressState.Store(ProgressChecking)
	u.prunePartialDownloads()
}

func (u *Updater) noteStorageShortfall() {
	if u.requiredBytes.Load() > 0 {
		return
	}
	need := u.totalBytes.Load()
	if need <= 0 {
		need = u.downloadedBytes.Load()
	}
	if need > 0 {
		u.requiredBytes.Store(need)
	}
}

func (u *Updater) setProgressState(state string) {
	u.progressState.Store(state)
}

func (u *Updater) addDownloaded(n int64) {
	if n > 0 {
		u.downloadedBytes.Add(n)
	}
}

func (u *Updater) addTotal(n int64) {
	if n <= 0 || u.totalStaged.Load() {
		return
	}
	u.totalBytes.Add(n)
}

type countingReader struct {
	r   io.Reader
	add func(int64)
}

func (c countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 && c.add != nil {
		c.add(int64(n))
	}
	return n, err
}

// endProgress sets the state for the result of updateAndUpgrade.
// The attempt is counted last, so clients that see it also see the new state.
func (u *Updater) endProgress(err error) {
	defer u.attemptsFinished.Add(1)
	u.totalStaged.Store(false)

	switch {
	case err == nil:
		u.clearBundleStorageMarker()
		u.clearPartialDownloads()
		// A repair is not a download the user approved.
		if !u.repairing.Load() {
			u.noteDownloaded()
		}
		u.endAppliedUpdate()
	case errors.Is(err, ErrSameIndex), errors.Is(err, ErrNoUpdateAvailable), errors.Is(err, ErrActionRequired):
		if u.cacheActive.Load() {
			u.setProgressState(ProgressRebuilding)
		} else {
			u.setProgressState(ProgressIdle)
		}
	case errors.Is(err, syscall.ENOSPC):
		u.noteStorageShortfall()
		u.setProgressState(ProgressStorage)
	default:
		u.setProgressState(ProgressFailed)
	}
}

// endAppliedUpdate waits for the filter list import. The state must be set before
// reading the counter, the reverse of EndFilterListCache, or it could get stuck.
func (u *Updater) endAppliedUpdate() {
	if !u.holdsIntelForApproval() {
		u.setProgressState(ProgressReady)
		return
	}
	u.setProgressState(ProgressRebuilding)
	if !u.cacheActive.Load() && u.listChecksFinished.Load() != u.listChecksAtBegin.Load() {
		u.setProgressState(ProgressReady)
	}
}

// countExistingFile counts an artifact that was copied from disk as downloaded.
// The staged total only includes files that were not installed.
func (d *Downloader) countExistingFile(path, sha256 string) {
	if d.u.totalStaged.Load() {
		sizes, _ := d.u.stagedSizes.Load().(map[string]int64)
		d.u.addDownloaded(sizes[sha256])
		return
	}
	info, err := os.Stat(path)
	if err != nil {
		return
	}
	d.u.addTotal(info.Size())
	d.u.addDownloaded(info.Size())
}
