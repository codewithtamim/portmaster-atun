//go:build android

package updates

import (
	"context"
	"errors"
	"net/http"
	"syscall"
	"time"

	"github.com/safing/portmaster/base/api"
	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/service/mgr"
)

// registerIntelAPI registers the endpoints to start and watch an intel download.
func (u *Updater) registerIntelAPI() error {
	if u.cfg.Name != intelUpdaterName {
		return nil
	}

	if err := api.RegisterEndpoint(api.Endpoint{
		Name:        "Intel Download Progress",
		Description: "Returns byte progress for the in-flight intel / filter-list download.",
		Path:        "updates/intel/progress",
		Read:        api.PermitUser,
		ReadMethod:  http.MethodGet,
		StructFunc:  u.handleIntelProgress,
	}); err != nil {
		return err
	}

	if err := api.RegisterEndpoint(api.Endpoint{
		Name:        "Force Intel Update",
		Description: "Starts an intel / filter-list download in the background.",
		Path:        "updates/intel/update",
		Write:       api.PermitUser,
		WriteMethod: http.MethodPost,
		ActionFunc:  u.handleIntelForceUpdate,
	}); err != nil {
		return err
	}

	if err := api.RegisterEndpoint(api.Endpoint{
		Name:        "Download GeoIP",
		Description: "Marks the GeoIP databases as needed and downloads them in the background if they are missing.",
		Path:        "updates/intel/geoip",
		Write:       api.PermitUser,
		WriteMethod: http.MethodPost,
		ActionFunc:  u.handleIntelGeoIP,
	}); err != nil {
		return err
	}

	u.adoptBundledIntel()
	return nil
}

func (u *Updater) handleIntelProgress(_ *api.Request) (any, error) {
	u.adoptBundledIntel()
	u.resumeAfterStorage()
	return u.Progress(), nil
}

// BeginFilterListCache marks the start of the filter list import.
// A running or failed download keeps its state, so it is not hidden.
func (u *Updater) BeginFilterListCache(total int64) {
	u.cacheActive.Store(true)
	u.cacheLoadedBytes.Store(0)
	if total > 0 {
		u.cacheTotalBytes.Store(total)
	}
	state := u.progressState.Load()
	switch state {
	case ProgressChecking, ProgressDownloading, ProgressFailed, ProgressStorage, ProgressAwaitingApproval:
		return
	default:
		// Keep a state that was set in the meantime.
		u.progressState.CompareAndSwap(state, ProgressRebuilding)
	}
}

// NoteFilterListCache records how many bytes of the list files were read.
func (u *Updater) NoteFilterListCache(loaded int64) {
	if loaded < 0 {
		return
	}
	total := u.cacheTotalBytes.Load()
	if total > 0 && loaded > total {
		loaded = total
	}
	u.cacheLoadedBytes.Store(loaded)
}

// EndFilterListCache marks the end of a filter list update pass, even if it had
// nothing to import.
func (u *Updater) EndFilterListCache() {
	u.cacheActive.Store(false)
	u.listChecksFinished.Add(1)
	u.progressState.CompareAndSwap(ProgressRebuilding, ProgressIdle)
	u.showStagedState()
	u.cacheLoadedBytes.Store(0)
	u.cacheTotalBytes.Store(0)
}

func (u *Updater) handleIntelForceUpdate(_ *api.Request) (string, error) {
	if u.needsSizeFirst() {
		u.startSizeCheck()
		return "Intel update check started.", nil
	}
	// Allowed on metered networks, as the user asked for it.
	if !u.startIntelDownload(false) {
		return "Intel update already started.", nil
	}
	return "Intel update started.", nil
}

// handleIntelGeoIP downloads GeoIP without approval, as the user just enabled a
// feature that needs it.
func (u *Updater) handleIntelGeoIP(_ *api.Request) (string, error) {
	u.noteGeoIPWanted()
	if u.geoIPInstalled(true) {
		return "GeoIP is installed.", nil
	}
	// Set before trying to start, so a download that is just ending sees it.
	u.geoIPRequested.Store(true)
	if !u.startIntelDownload(true) {
		return "GeoIP download queued.", nil
	}
	return "GeoIP download started.", nil
}

// startIntelDownload returns false if a download is already running. With reinstall,
// the installed release is installed again to fetch missing files, such as GeoIP.
func (u *Updater) startIntelDownload(reinstall bool) bool {
	if !u.forcePending.CompareAndSwap(false, true) {
		return false
	}
	if reinstall {
		// This download covers the GeoIP request.
		u.geoIPRequested.Store(false)
	}
	u.noteApproval()
	u.stagedState.Store("")
	// Set before returning, so the next poll does not read the previous state.
	u.setProgressState(ProgressChecking)
	u.m.Go("force intel update", func(w *mgr.WorkerCtx) error {
		defer func() {
			u.forcePending.Store(false)
			if u.geoIPRequested.Swap(false) && !u.geoIPInstalled(true) {
				u.startIntelDownload(true)
			}
		}()

		finished := u.attemptsFinished.Load()
		err := u.waitForRunningUpdate(w.Ctx())
		if err == nil {
			if reinstall {
				// The approved total does not include GeoIP.
				u.totalStaged.Store(false)
			}
			// The bundled lists might not include GeoIP.
			if u.adoptBundledIntel() && !reinstall {
				u.clearApproval()
				u.attemptsFinished.Add(1)
				return nil
			}
			u.indexLock.Lock()
			installed := u.index != nil && len(u.index.Artifacts) > 0
			u.indexLock.Unlock()
			if !installed {
				if need := u.bundleStorageShortfall(); need > 0 {
					u.requiredBytes.Store(need)
					err = syscall.ENOSPC
				}
			}
		}
		if err == nil {
			err = u.updateAndUpgrade(w, u.getIndexURLsWithLock(), false, true)
			// Never reinstall an older index served from a stale cache.
			if reinstall && errors.Is(err, ErrSameIndex) && u.fetchedInstalledRelease() {
				// Without index URLs, the index that was just downloaded is used.
				err = u.updateAndUpgrade(w, nil, true, true)
			}
		}
		// updateAndUpgrade reports no progress if it refuses to start.
		if u.attemptsFinished.Load() == finished {
			u.endProgress(err)
		}
		u.endApprovedAttempt(err)
		// Do not return the error, as the manager would restart the worker at once.
		// endApprovedAttempt schedules the next try.
		if err != nil && !errors.Is(err, ErrSameIndex) && !errors.Is(err, ErrNoUpdateAvailable) {
			log.Warningf("updates/%s: update failed: %s", u.cfg.Name, err)
		}
		return nil
	})
	return true
}

// waitForRunningUpdate waits until a background check releases the update lock,
// as updateAndUpgrade refuses to start until then.
func (u *Updater) waitForRunningUpdate(ctx context.Context) error {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for u.isUpdateRunning.IsSet() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
	return nil
}
