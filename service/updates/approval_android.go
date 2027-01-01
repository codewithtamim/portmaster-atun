//go:build android

package updates

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/base/utils/aconn"
	"github.com/safing/portmaster/service/mgr"
)

// checkFailureShownAfter is the number of consecutive failed background checks
// after which the failure is shown.
const checkFailureShownAfter = checkRetries + 1

// checkFailureShown returns whether a failed background check is shown to the user.
// Without a usable network, checks are expected to fail.
func checkFailureShown(failures int32, state aconn.DeviceState) bool {
	connected := (state.Wifi || state.Cellular) && !state.Captive
	return connected && failures >= checkFailureShownAfter
}

// Retry delays of an approved download. The delay doubles after every failure.
const (
	approvedRetryFirst = 30 * time.Second
	approvedRetryLast  = 16 * time.Minute
)

// approvalMaxAge is how long an unfinished download stays approved.
const approvalMaxAge = 24 * time.Hour

func (u *Updater) holdsIntelForApproval() bool {
	return u.cfg.Name == intelUpdaterName
}

func intelProgressMetered() bool {
	return aconn.CurrentDeviceState().Metered
}

// firstDownloadMarker returns the path of the file that marks a finished download.
// It is outside of the list directory, as app updates replace that.
func (u *Updater) firstDownloadMarker() string {
	return filepath.Clean(u.cfg.Directory) + ".downloaded"
}

func (u *Updater) downloadedSinceInstall() bool {
	_, err := os.Stat(u.firstDownloadMarker())
	return err == nil
}

// BuiltInListsInUse returns whether no intel download has finished since install.
func (u *Updater) BuiltInListsInUse() bool {
	return u.holdsIntelForApproval() && !u.downloadedSinceInstall()
}

// InstalledPublished returns the publish date of the installed index.
// It is zero without an index or if the index was generated locally.
func (u *Updater) InstalledPublished() time.Time {
	u.indexLock.Lock()
	defer u.indexLock.Unlock()
	if u.index == nil || u.index.isLocallyGenerated {
		return time.Time{}
	}
	return u.index.Published
}

func (u *Updater) noteDownloaded() {
	if !u.holdsIntelForApproval() || u.downloadedSinceInstall() {
		return
	}
	if err := os.WriteFile(u.firstDownloadMarker(), nil, 0o600); err != nil {
		log.Warningf("updates/%s: failed to record the first download: %s", u.cfg.Name, err)
	}
}

// approvalMarker returns the path of the file that marks a download as approved.
// It is on disk, so an interrupted download continues after a restart.
func (u *Updater) approvalMarker() string {
	return filepath.Clean(u.cfg.Directory) + ".approved"
}

func (u *Updater) noteApproval() {
	u.approvedRetryDelay.Store(0)
	if err := os.WriteFile(u.approvalMarker(), nil, 0o600); err != nil {
		log.Warningf("updates/%s: failed to record the approved download: %s", u.cfg.Name, err)
	}
}

func (u *Updater) approvalPending() bool {
	info, err := os.Stat(u.approvalMarker())
	if err != nil {
		return false
	}
	if time.Since(info.ModTime()) > approvalMaxAge {
		u.clearApproval()
		return false
	}
	return true
}

func (u *Updater) clearApproval() {
	u.approvedRetryDelay.Store(0)
	if err := os.Remove(u.approvalMarker()); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Warningf("updates/%s: failed to clear the approved download: %s", u.cfg.Name, err)
	}
}

// availableDiskBytes returns the available bytes on the filesystem of the given
// directory. It is replaced in tests.
var availableDiskBytes = statfsAvailableBytes

func statfsAvailableBytes(dir string) (int64, bool) {
	target := filepath.Clean(dir)
	for {
		var st syscall.Statfs_t
		if err := syscall.Statfs(target, &st); err == nil {
			return int64(st.Bavail) * int64(st.Bsize), true
		}
		parent := filepath.Dir(target)
		if parent == target {
			return 0, false
		}
		target = parent
	}
}

// bundleStorageMarker returns the path of the file the app writes when there is no
// space to unpack the bundled lists. It holds their size.
func (u *Updater) bundleStorageMarker() string {
	return filepath.Clean(u.cfg.Directory) + ".storage"
}

func (u *Updater) bundleStorageShortfall() int64 {
	if !u.holdsIntelForApproval() {
		return 0
	}
	data, err := os.ReadFile(u.bundleStorageMarker())
	if err != nil {
		return 0
	}
	size, err := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
	if err != nil || size <= 0 {
		return 0
	}
	return size + importStorage(size)
}

func (u *Updater) clearBundleStorageMarker() {
	if !u.holdsIntelForApproval() {
		return
	}
	if err := os.Remove(u.bundleStorageMarker()); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Warningf("updates/%s: failed to clear the bundle storage marker: %s", u.cfg.Name, err)
	}
}

// adoptBundledIntel loads bundled lists that were unpacked after the updater was
// created. If they could not be unpacked, it reports the missing storage.
func (u *Updater) adoptBundledIntel() bool {
	if !u.holdsIntelForApproval() {
		return false
	}
	u.indexLock.Lock()
	installed := u.index != nil && len(u.index.Artifacts) > 0
	u.indexLock.Unlock()
	if installed {
		u.clearBundleStorageMarker()
		return false
	}

	indexPath := filepath.Join(u.cfg.Directory, u.cfg.IndexFile)
	if index, err := u.loadInstalledIndex(indexPath); err == nil && len(index.Artifacts) > 0 {
		if verifyErr := u.verifyInstalled(index); verifyErr == nil {
			u.indexLock.Lock()
			// Check if an update was installed in the meantime.
			if u.index != nil && len(u.index.Artifacts) > 0 {
				u.indexLock.Unlock()
				return false
			}
			u.index = index
			u.corruptedInstallation = nil
			u.indexLock.Unlock()
			u.clearBundleStorageMarker()
			u.requiredBytes.Store(0)
			u.stagedState.Store("")
			u.setProgressState(ProgressRebuilding)
			u.EventResourcesUpdated.Submit(struct{}{})
			return true
		}
	}

	if need := u.bundleStorageShortfall(); need > 0 {
		u.requiredBytes.Store(need)
		u.setStagedState(ProgressStorage)
	}
	return false
}

// endApprovedAttempt clears the approval or schedules the next try.
// A full disk is not retried, as the user needs to free space first.
func (u *Updater) endApprovedAttempt(err error) {
	switch {
	case err == nil, errors.Is(err, ErrSameIndex), errors.Is(err, ErrNoUpdateAvailable),
		errors.Is(err, syscall.ENOSPC):
		u.clearApproval()
	case u.approvalPending():
		u.retryApprovedDownload()
	}
}

// retryApprovedDownload schedules the next try, or clears the approval if all
// retries are used up.
func (u *Updater) retryApprovedDownload() {
	u.configureLock.Lock()
	autoCheck := u.cfg.AutoCheck
	u.configureLock.Unlock()
	if !autoCheck {
		return
	}
	delay := 2 * time.Duration(u.approvedRetryDelay.Load())
	if delay == 0 {
		delay = approvedRetryFirst
	}
	if delay > approvedRetryLast {
		log.Warningf("updates/%s: giving up on the approved download", u.cfg.Name)
		u.clearApproval()
		return
	}
	u.approvedRetryDelay.Store(int64(delay))
	log.Infof("updates/%s: trying the approved download again in %s", u.cfg.Name, delay)
	u.updateCheckWorkerMgr.Delay(delay)
}

// stageIntelForApproval holds back the first download and downloads on metered
// networks for approval. Corrupted files are repaired without approval.
func (u *Updater) stageIntelForApproval(w *mgr.WorkerCtx) error {
	u.resumeImport()
	repair, update, err := u.stageIntel(w)
	if err != nil {
		if u.approvalPending() {
			u.retryApprovedDownload()
		} else {
			u.retryFailedCheck()
		}
		return err
	}
	if update {
		log.Infof("updates/%s: downloading update on an unmetered network", u.cfg.Name)
		err := u.updateAndUpgrade(w, u.getIndexURLsWithLock(), false, true)
		u.endApprovedAttempt(err)
		if err != nil && !errors.Is(err, ErrSameIndex) && !errors.Is(err, ErrNoUpdateAvailable) {
			// Do not return the error, the next check tries again.
			log.Warningf("updates/%s: automatic update failed: %s", u.cfg.Name, err)
		}
		return nil
	}
	if !repair {
		return nil
	}

	log.Warningf("updates/%s: repairing corrupted files", u.cfg.Name)
	u.repairing.Store(true)
	// Without index URLs, the index saved by stageIntel is used.
	if err := u.updateAndUpgrade(w, nil, false, true); err != nil {
		log.Warningf("updates/%s: repair failed: %s", u.cfg.Name, err)
	}
	return nil
}

// stageIntel checks for an update and returns whether to repair the installed files
// or to download the update without approval.
func (u *Updater) stageIntel(w *mgr.WorkerCtx) (repair, update bool, err error) {
	if u.forcePending.Load() || !u.isUpdateRunning.SetToIf(false, true) {
		return false, false, nil
	}
	defer u.isUpdateRunning.UnSet()

	if u.adoptBundledIntel() {
		return false, false, nil
	}
	if u.corruptedInstallation == nil && u.geoIPMissing() {
		// Treat missing GeoIP files as corruption to get them repaired.
		u.corruptedInstallation = errors.New("GeoIP is needed but not installed")
	}
	corrupted := u.corruptedInstallation != nil
	u.indexLock.Lock()
	installed := u.index != nil && len(u.index.Artifacts) > 0
	u.indexLock.Unlock()
	if !installed {
		if need := u.bundleStorageShortfall(); need > 0 {
			u.requiredBytes.Store(need)
			u.setStagedState(ProgressStorage)
			return false, false, nil
		}
	}
	downloader := NewDownloader(u, u.getIndexURLsWithLock())
	if err := downloader.updateIndex(w.Ctx()); err != nil {
		// Without intact lists nothing is filtered, so always show the failure.
		failures := u.backgroundCheckFailures.Add(1)
		if corrupted || !installed || checkFailureShown(failures, aconn.CurrentDeviceState()) {
			u.setStagedState(ProgressFailed)
		}
		return false, false, fmt.Errorf("stage intel index: %w", err)
	}
	u.backgroundCheckFailures.Store(0)

	u.indexLock.Lock()
	current := u.index
	u.indexLock.Unlock()
	if current != nil {
		// updateAndUpgrade does the same check, so do not offer what it would refuse.
		if err := current.ShouldUpgradeTo(downloader.index); err != nil {
			switch {
			case corrupted && errors.Is(err, ErrSameIndex) && sameIndexVersion(current, downloader.index):
				return true, false, nil
			case corrupted:
				log.Warningf("updates/%s: cannot repair corrupted files: %s", u.cfg.Name, err)
				u.setStagedState(ProgressFailed)
				return false, false, nil
			case !errors.Is(err, ErrSameIndex):
				log.Warningf("updates/%s: not offering update: %s", u.cfg.Name, err)
			}
			u.clearApproval()
			u.setStagedState(ProgressReady)
			return false, false, nil
		}
	}

	updateUnasked := current != nil && !corrupted && u.downloadedSinceInstall()
	if !intelProgressMetered() && (updateUnasked || u.approvalPending()) {
		return false, true, nil
	}

	present := installedChecksums(current, corrupted)
	for _, artifact := range downloader.index.Artifacts {
		if u.skipsArtifact(artifact) {
			present[artifact.SHA256] = true
		}
	}
	knownSizes, _ := u.stagedSizes.Load().(map[string]int64)
	sizes, total, known := pendingArtifactBytes(w.Ctx(), downloader.index, present, knownSizes)
	if u.forcePending.Load() {
		return false, false, nil
	}
	var need int64
	if total > 0 {
		need = u.updateStorage(downloader.index, sizes)
	}
	u.requiredBytes.Store(need)
	if !u.hasStorageFor(need) {
		u.setStagedState(ProgressStorage)
		log.Warningf("updates/%s: not offering %d-byte download: it needs %d bytes of free storage", u.cfg.Name, total, need)
		return false, false, nil
	}
	if known && total == 0 && current != nil {
		// Only the index changes, so there is no download to approve.
		return false, true, nil
	}
	u.stagedSizes.Store(sizes)
	u.downloadedBytes.Store(0)
	u.totalBytes.Store(total)
	// If the size is unknown, the download sums up the response sizes instead.
	u.totalStaged.Store(total > 0)
	u.setStagedState(ProgressAwaitingApproval)
	log.Infof("updates/%s: waiting for approval of %d bytes", u.cfg.Name, total)
	return false, false, nil
}

// sameIndexVersion returns whether both indexes are the same release.
// ErrSameIndex is also returned for an older index from a stale cache.
func sameIndexVersion(current, fetched *Index) bool {
	return current.Name == fetched.Name && current.versionNum != nil && fetched.versionNum != nil &&
		current.versionNum.Equal(fetched.versionNum) &&
		(current.isLocallyGenerated || current.Published.Equal(fetched.Published))
}

// fetchedInstalledRelease returns whether the last downloaded index is the installed
// release.
func (u *Updater) fetchedInstalledRelease() bool {
	fetched, err := LoadIndex(filepath.Join(u.cfg.DownloadDirectory, u.cfg.IndexFile), u.cfg.Platform, u.cfg.Verify)
	if err != nil {
		log.Warningf("updates/%s: failed to load the fetched index: %s", u.cfg.Name, err)
		return false
	}
	u.indexLock.Lock()
	current := u.index
	u.indexLock.Unlock()
	return current != nil && sameIndexVersion(current, fetched)
}

// setStagedState sets the state of a background check, unless a user request owns
// the state. During a filter list import, it is set when the import ends.
func (u *Updater) setStagedState(state string) {
	if u.forcePending.Load() {
		return
	}
	// Store first, the reverse of EndFilterListCache, or the state could get lost.
	u.stagedState.Store(state)
	if !u.cacheActive.Load() {
		u.showStagedState()
	}
}

func (u *Updater) showStagedState() {
	state, _ := u.stagedState.Swap("").(string)
	if state != "" && !u.forcePending.Load() {
		u.setProgressState(state)
	}
}

// installedChecksums returns the checksums of files that do not need to be downloaded.
func installedChecksums(current *Index, corrupted bool) map[string]bool {
	installed := make(map[string]bool)
	if current == nil || corrupted {
		return installed
	}
	for _, artifact := range current.Artifacts {
		if artifact != nil && artifact.SHA256 != "" {
			installed[artifact.SHA256] = true
		}
	}
	return installed
}

// pendingArtifactBytes returns the download sizes by checksum and in total. If any is
// unknown, so is the total, or the progress could exceed 100%.
func pendingArtifactBytes(ctx context.Context, index *Index, installed map[string]bool, knownSizes map[string]int64) (sizes map[string]int64, total int64, known bool) {
	if index == nil {
		return nil, 0, false
	}
	client := http.Client{Timeout: 15 * time.Second}
	sizes = make(map[string]int64)
	for _, artifact := range index.Artifacts {
		if artifact == nil || installed[artifact.SHA256] {
			continue
		}
		if size, ok := knownSizes[artifact.SHA256]; ok && artifact.SHA256 != "" {
			sizes[artifact.SHA256] = size
			total += size
			continue
		}
		if len(artifact.URLs) == 0 {
			return nil, 0, false
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodHead, artifact.URLs[0], nil)
		if err != nil {
			log.Debugf("updates: failed to build HEAD request for %s: %s", artifact.URLs[0], err)
			return nil, 0, false
		}
		resp, err := doWithLookupRetry(&client, req)
		if err != nil {
			log.Debugf("updates: failed to size artifact %s: %s", artifact.URLs[0], err)
			return nil, 0, false
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK || resp.ContentLength <= 0 {
			log.Debugf("updates: no size for artifact %s: status %d", artifact.URLs[0], resp.StatusCode)
			return nil, 0, false
		}
		sizes[artifact.SHA256] = resp.ContentLength
		total += resp.ContentLength
	}
	return sizes, total, true
}
