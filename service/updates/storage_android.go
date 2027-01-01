//go:build android

package updates

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/safing/portmaster/base/log"
)

// The index has no unpacked sizes and the database needs more space during an
// import than after it, so these are measured, with some margin.
const (
	importBaseBytes    = 20_000_000
	importBytesPerByte = 4

	// importMinFreeBytes is always left free, as databases fail on a full disk.
	importMinFreeBytes = 10_000_000
	// downloadSpareBytes covers what else is written between download and import.
	downloadSpareBytes = 10_000_000

	listFileSuffix = ".dsdl"
)

func importStorage(listBytes int64) int64 {
	return importBaseBytes + importBytesPerByte*listBytes + importMinFreeBytes
}

// unpackedSize estimates the size of an artifact on disk. GeoIP files are the only
// packed ones and grow to 2.1 times their size.
func unpackedSize(artifact *Artifact, size int64) int64 {
	if artifact.Unpack == "" {
		return size
	}
	return size * 5 / 2
}

func fileSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
}

func (u *Updater) hasStorageFor(needed int64) bool {
	if needed <= 0 {
		return true
	}
	avail, ok := availableDiskBytes(u.cfg.Directory)
	return !ok || avail >= needed
}

// updateStorage returns the free space needed to download, install and import the
// update. sizes holds the download sizes by checksum. All other files are copied from
// the installed version.
func (u *Updater) updateStorage(index *Index, sizes map[string]int64) int64 {
	d := &Downloader{u: u, index: index}
	var files, lists int64
	var newLists bool
	for _, artifact := range index.Artifacts {
		isList := strings.HasSuffix(artifact.Filename, listFileSuffix)
		size, pending := sizes[artifact.SHA256]
		if pending {
			size = unpackedSize(artifact, size)
			files += size
			newLists = newLists || isList
			for _, url := range artifact.URLs {
				files -= fileSize(d.partialPath(url))
			}
		} else {
			size = fileSize(filepath.Join(u.cfg.Directory, artifact.Filename))
			files += size
		}
		if isList {
			lists += size
		}
	}
	need := max(files, 0) + downloadSpareBytes
	if newLists {
		need += importStorage(lists)
	}
	return need
}

// checkStorage returns ENOSPC if there is not enough space for the update.
func (d *Downloader) checkStorage(ctx context.Context) error {
	if !d.u.holdsIntelForApproval() {
		return nil
	}
	present := make(map[string]bool)
	for _, artifact := range d.index.Artifacts {
		if _, ok := d.existingFiles[artifact.SHA256]; ok || d.u.skipsArtifact(artifact) {
			present[artifact.SHA256] = true
		}
	}
	knownSizes, _ := d.u.stagedSizes.Load().(map[string]int64)
	sizes, total, known := pendingArtifactBytes(ctx, d.index, present, knownSizes)
	if !known {
		// The import checks again.
		return nil
	}
	if total > 0 && !d.u.totalStaged.Load() {
		// Otherwise the total grows with every file and the progress jumps back.
		d.u.stagedSizes.Store(sizes)
		d.u.totalBytes.Store(total)
		d.u.totalStaged.Store(true)
	}
	need := d.u.updateStorage(d.index, sizes)
	d.u.requiredBytes.Store(need)
	if !d.u.hasStorageFor(need) {
		return fmt.Errorf("update needs %d bytes of free storage: %w", need, syscall.ENOSPC)
	}
	return nil
}

// CheckImportStorage returns ENOSPC if there is not enough space to import filter
// list files of the given size. The import is then held back until there is.
func (u *Updater) CheckImportStorage(listBytes int64) error {
	need := importStorage(listBytes)
	if u.hasStorageFor(need) {
		u.importRequiredBytes.Store(0)
		return nil
	}
	u.importRequiredBytes.Store(need)
	return fmt.Errorf("import needs %d bytes of free storage: %w", need, syscall.ENOSPC)
}

// CheckRunningImport returns ENOSPC if the storage is almost full.
func (u *Updater) CheckRunningImport() error {
	if u.hasStorageFor(importMinFreeBytes) {
		return nil
	}
	u.importRequiredBytes.Store(importStorage(u.cacheTotalBytes.Load()))
	return fmt.Errorf("storage is almost full: %w", syscall.ENOSPC)
}

// resumeImport starts a held back import once there is enough storage. It returns
// whether one was held back.
func (u *Updater) resumeImport() bool {
	need := u.importRequiredBytes.Load()
	if need <= 0 {
		return false
	}
	if u.hasStorageFor(need) && u.importRequiredBytes.CompareAndSwap(need, 0) {
		log.Infof("updates/%s: importing the filter lists, as there is enough storage again", u.cfg.Name)
		u.progressState.CompareAndSwap(ProgressStorage, ProgressIdle)
		u.EventResourcesUpdated.Submit(struct{}{})
	}
	return true
}

// resumeAfterStorage continues what was held back for missing storage once there is
// enough. A held back download is offered again.
func (u *Updater) resumeAfterStorage() {
	if u.resumeImport() {
		return
	}
	need := u.requiredBytes.Load()
	if u.forcePending.Load() || u.isUpdateRunning.IsSet() || u.bundleStorageShortfall() > 0 ||
		need <= 0 || !u.hasStorageFor(need) || !u.progressState.CompareAndSwap(ProgressStorage, ProgressIdle) {
		return
	}
	u.configureLock.Lock()
	autoCheck := u.cfg.AutoCheck
	u.configureLock.Unlock()
	if autoCheck {
		u.TriggerUpdateCheck()
	}
}
