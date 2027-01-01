//go:build android

package filterlists

import (
	"errors"
	"sync"
	"time"

	"github.com/safing/portmaster/base/database"
	"github.com/safing/portmaster/base/database/record"
	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/service/updates"
)

// importCheckpointKey must stay outside of filterListKeyPrefix, or the cleanup
// of obsolete entries would remove the checkpoint.
const importCheckpointKey = cacheDBPrefix + "/importCheckpoint"

// importCheckpointEvery is the number of records between checkpoints. Each
// checkpoint syncs the cache database, so do not set this too low.
const importCheckpointEvery = 50_000

type importFileProgress struct {
	Version   string
	Persisted int
}

// importCheckpoint holds the progress of an unfinished import. Importing all
// lists takes minutes on a phone and Android may kill the process at any time.
type importCheckpoint struct {
	record.Base
	sync.Mutex

	// StartedAt is kept when resuming, so that the cleanup does not remove
	// entries written before the interruption.
	StartedAt int64
	Files     map[string]importFileProgress
}

var (
	checkpointLock sync.Mutex
	checkpoint     *importCheckpoint
)

func loadImportCheckpoint() *importCheckpoint {
	r, err := cache.Get(importCheckpointKey)
	if err != nil {
		if !errors.Is(err, database.ErrNotFound) {
			log.Warningf("intel/filterlists: failed to read import checkpoint: %s", err)
		}
		return nil
	}
	// The database cache may still return the record finishImport deleted.
	// Reusing it would also delete the new checkpoint.
	if r.Meta() != nil && r.Meta().IsDeleted() {
		return nil
	}
	cp := new(importCheckpoint)
	if r.IsWrapped() {
		if err := record.Unwrap(r, cp); err != nil {
			log.Warningf("intel/filterlists: failed to read import checkpoint: %s", err)
			return nil
		}
	} else {
		stored, ok := r.(*importCheckpoint)
		if !ok {
			return nil
		}
		cp = stored
	}
	return cp
}

// beginImport starts the import of files or resumes an interrupted one. It
// returns when the import first started.
func beginImport(files []*updates.Artifact, now time.Time) time.Time {
	checkpointLock.Lock()
	defer checkpointLock.Unlock()

	cp := loadImportCheckpoint()
	if cp != nil && !checkpointMatches(cp, files) {
		cp = nil
	}
	if cp == nil {
		cp = &importCheckpoint{
			StartedAt: now.Unix(),
			Files:     make(map[string]importFileProgress),
		}
		cp.SetKey(importCheckpointKey)
	} else {
		log.Infof("intel/filterlists: resuming an interrupted import that began %s", time.Unix(cp.StartedAt, 0))
	}
	checkpoint = cp
	return time.Unix(cp.StartedAt, 0)
}

func checkpointMatches(cp *importCheckpoint, files []*updates.Artifact) bool {
	if len(cp.Files) == 0 {
		return false
	}
	versions := make(map[string]string, len(files))
	for _, file := range files {
		versions[file.Filename] = file.Version
	}
	for name, progress := range cp.Files {
		if versions[name] != progress.Version {
			return false
		}
	}
	return true
}

func importResumePoint(file *updates.Artifact) int {
	checkpointLock.Lock()
	defer checkpointLock.Unlock()

	if checkpoint == nil {
		return 0
	}
	progress, ok := checkpoint.Files[file.Filename]
	if !ok || progress.Version != file.Version {
		return 0
	}
	log.Infof("intel/filterlists: %s already has %d records in the cache, writing the rest", file.Filename, progress.Persisted)
	return progress.Persisted
}

func noteImported(file *updates.Artifact, persisted int, final bool) {
	checkpointLock.Lock()
	defer checkpointLock.Unlock()

	if checkpoint == nil {
		return
	}
	// Compare with the last checkpoint, as a resumed import may continue at any
	// record count.
	if !final && persisted-checkpoint.Files[file.Filename].Persisted < importCheckpointEvery {
		return
	}
	checkpoint.Files[file.Filename] = importFileProgress{
		Version:   file.Version,
		Persisted: persisted,
	}
	if err := cache.Put(checkpoint); err != nil {
		log.Warningf("intel/filterlists: failed to save import checkpoint: %s", err)
		return
	}
	if err := persistCache(); err != nil {
		log.Warningf("intel/filterlists: failed to sync import checkpoint: %s", err)
	}
}

// finishImport removes the checkpoint. Call it only after the new cache version
// was saved.
func finishImport() {
	checkpointLock.Lock()
	defer checkpointLock.Unlock()

	checkpoint = nil
	err := cache.Delete(importCheckpointKey)
	if err != nil && !errors.Is(err, database.ErrNotFound) {
		log.Warningf("intel/filterlists: failed to remove import checkpoint: %s", err)
	}
}
