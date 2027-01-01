//go:build android

package pebble

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	crdb "github.com/cockroachdb/pebble/v2"

	"github.com/safing/portmaster/base/database/iterator"
	"github.com/safing/portmaster/base/database/query"
	"github.com/safing/portmaster/base/database/record"
	"github.com/safing/portmaster/base/database/storage"
	"github.com/safing/portmaster/base/log"
)

const (
	// Limit the memory used by the database.
	blockCacheSize = 8 << 20
	memTableSize   = 2 << 20
	maxOpenFiles   = 64

	// batchCommitSize is the number of changes after which a batch is committed
	// in order to limit its memory usage.
	batchCommitSize = 1000
)

// UnsyncedDatabases do not sync every write to save battery, so their data must be
// fetchable again. Must be set before the database is opened.
var UnsyncedDatabases = map[string]bool{}

var (
	errClosed = errors.New("pebble: database is closed")

	// errFailed is returned for all writes after a fatal write error.
	errFailed = errors.New("pebble: database failed and only accepts reads until the next start")
)

// opened holds all open databases by name.
var (
	openedLock sync.Mutex
	opened     = map[string]*Pebble{}
)

// Sync writes the named database to disk, if it is open. Recent writes of unsynced
// databases are otherwise lost when Android kills the process.
func Sync(name string) (err error) {
	openedLock.Lock()
	p := opened[name]
	openedLock.Unlock()
	if p == nil {
		return nil
	}
	defer p.recoverWrite(&err)
	if err := p.rLockWritable(); err != nil {
		if errors.Is(err, errClosed) {
			return nil
		}
		return err
	}
	defer p.closeLock.RUnlock()
	// A synced write also syncs everything written before it.
	return p.db.LogData([]byte("sync"), crdb.Sync)
}

// Pebble database made pluggable for portbase.
type Pebble struct {
	name  string
	db    *crdb.DB
	write *crdb.WriteOptions

	// closeLock must be read-locked when using db, as pebble panics when a
	// closed database is used.
	closeLock sync.RWMutex
	closed    bool

	// failed is set when a write panicked, see recoverWrite.
	failed atomic.Bool
}

func init() {
	_ = storage.Register("pebble", NewPebble)
}

// NewPebble opens/creates a pebble database.
func NewPebble(name, location string) (storage.Interface, error) {
	write := crdb.Sync
	if UnsyncedDatabases[name] {
		write = crdb.NoSync
	}
	p, err := open(name, location, write)
	if err != nil && UnsyncedDatabases[name] && crdb.IsCorruptionError(err) {
		// Start with an empty database, as the data can be fetched again.
		log.Errorf("database: pebble %s is corrupt, starting with an empty one: %s", name, err)
		if err := os.RemoveAll(filepath.Join(location, "db")); err != nil {
			return nil, fmt.Errorf("failed to remove corrupt database: %w", err)
		}
		p, err = open(name, location, write)
	}
	if err != nil {
		return nil, err
	}
	openedLock.Lock()
	opened[name] = p
	openedLock.Unlock()
	return p, nil
}

func open(name, location string, write *crdb.WriteOptions) (*Pebble, error) {
	db, err := crdb.Open(filepath.Join(location, "db"), &crdb.Options{
		CacheSize:    blockCacheSize,
		MemTableSize: memTableSize,
		MaxOpenFiles: maxOpenFiles,
		Logger:       &logger{name: name},
		EventListener: &crdb.EventListener{
			// Only log, as the default is Fatalf and the read returns an error too.
			DataCorruption: func(info crdb.DataCorruptionInfo) {
				log.Errorf("database: pebble %s: data corruption: %s", name, info)
			},
		},
	})
	if err != nil {
		return nil, err
	}

	return &Pebble{
		name:  name,
		db:    db,
		write: write,
	}, nil
}

// rLockOpen read-locks closeLock, or returns an error if the database is closed.
// On success, the caller must call closeLock.RUnlock.
func (p *Pebble) rLockOpen() error {
	p.closeLock.RLock()
	if p.closed {
		p.closeLock.RUnlock()
		return errClosed
	}
	return nil
}

// rLockWritable is like rLockOpen, but also returns an error if a write failed before.
func (p *Pebble) rLockWritable() error {
	if p.failed.Load() {
		return errFailed
	}
	return p.rLockOpen()
}

// recoverWrite turns a panic of a pebble write into an error, eg. when the disk
// is full. Pebble cannot write anymore after that. Must be deferred directly.
func (p *Pebble) recoverWrite(err *error) {
	r := recover()
	if r == nil {
		return
	}
	p.failed.Store(true)
	log.Criticalf("database: pebble %s: write failed, no longer accepting writes: %v", p.name, r)
	*err = fmt.Errorf("%w: %v", errFailed, r)
}

// guard runs a pebble write with recoverWrite. It must not wrap any other code,
// as every panic marks the database as failed.
func (p *Pebble) guard(write func() error) (err error) {
	defer p.recoverWrite(&err)
	return write()
}

// closeBatch closes the batch, unless a write failed, as pebble may still use it.
func (p *Pebble) closeBatch(b *crdb.Batch) {
	if !p.failed.Load() {
		_ = b.Close()
	}
}

// Get returns a database record.
func (p *Pebble) Get(key string) (record.Record, error) {
	if err := p.rLockOpen(); err != nil {
		return nil, err
	}
	defer p.closeLock.RUnlock()

	value, closer, err := p.db.Get([]byte(key))
	if err != nil {
		if errors.Is(err, crdb.ErrNotFound) {
			return nil, storage.ErrNotFound
		}
		return nil, err
	}

	duplicate := make([]byte, len(value))
	copy(duplicate, value)
	_ = closer.Close()

	return record.NewRawWrapper(p.name, key, duplicate)
}

// GetMeta returns the metadata of a database record.
func (p *Pebble) GetMeta(key string) (*record.Meta, error) {
	r, err := p.Get(key)
	if err != nil {
		return nil, err
	}

	return r.Meta(), nil
}

// Put stores a record in the database.
func (p *Pebble) Put(r record.Record) (record.Record, error) {
	data, err := r.MarshalRecord(r)
	if err != nil {
		return nil, err
	}

	if err := p.rLockWritable(); err != nil {
		return nil, err
	}
	defer p.closeLock.RUnlock()

	err = p.guard(func() error { return p.db.Set([]byte(r.DatabaseKey()), data, p.write) })
	if err != nil {
		return nil, err
	}
	return r, nil
}

// PutMany stores many records in the database.
// Records are committed in chunks, not as one atomic transaction.
func (p *Pebble) PutMany(shadowDelete bool) (chan<- record.Record, <-chan error) {
	batch := make(chan record.Record, 100)
	errs := make(chan error, 1)

	go func() {
		err := p.putBatch(batch, shadowDelete)
		// Drain the channel after an error, so that the caller does not block on it.
		for range batch { //nolint:revive // Only drain.
		}
		errs <- err
	}()

	return batch, errs
}

// putBatch writes all records from the channel. It does not hold closeLock while
// waiting for records, in order to not block Shutdown.
func (p *Pebble) putBatch(batch <-chan record.Record, shadowDelete bool) error {
	if err := p.rLockWritable(); err != nil {
		return err
	}
	b := p.db.NewBatch()
	p.closeLock.RUnlock()

	defer func() {
		if err := p.rLockWritable(); err != nil {
			return
		}
		_ = b.Close()
		p.closeLock.RUnlock()
	}()

	for r := range batch {
		if err := p.batchPutOrDelete(b, shadowDelete, r); err != nil {
			return err
		}
		if err := p.lockedCommitIfFull(b); err != nil {
			return err
		}
	}
	return p.lockedCommit(b)
}

func (p *Pebble) batchPutOrDelete(b *crdb.Batch, shadowDelete bool, r record.Record) (err error) {
	r.Lock()
	defer r.Unlock()

	if !shadowDelete && r.Meta().IsDeleted() {
		// Immediate delete.
		err = b.Delete([]byte(r.DatabaseKey()), nil)
	} else {
		// Put or shadow delete.
		var data []byte
		data, err = r.MarshalRecord(r)
		if err == nil {
			err = b.Set([]byte(r.DatabaseKey()), data, nil)
		}
	}

	return err
}

// Delete deletes a record from the database.
func (p *Pebble) Delete(key string) error {
	if err := p.rLockWritable(); err != nil {
		return err
	}
	defer p.closeLock.RUnlock()

	return p.guard(func() error { return p.db.Delete([]byte(key), p.write) })
}

// Query returns an iterator for the supplied query.
func (p *Pebble) Query(q *query.Query, local, internal bool) (*iterator.Iterator, error) {
	_, err := q.Check()
	if err != nil {
		return nil, fmt.Errorf("invalid query: %w", err)
	}

	// The lock is released by queryExecutor.
	if err := p.rLockOpen(); err != nil {
		return nil, err
	}
	queryIter := iterator.New()

	go p.queryExecutor(queryIter, q, local, internal)
	return queryIter, nil
}

func (p *Pebble) queryExecutor(queryIter *iterator.Iterator, q *query.Query, local, internal bool) {
	defer p.closeLock.RUnlock()

	prefix := []byte(q.DatabaseKeyPrefix())
	err := func() error {
		it, err := p.newPrefixIter(prefix)
		if err != nil {
			return err
		}
		defer func() {
			_ = it.Close()
		}()

		for it.First(); it.Valid(); it.Next() {
			value, err := it.ValueAndErr()
			if err != nil {
				return err
			}

			iterWrapper, err := record.NewRawWrapper(p.name, string(it.Key()), value)
			if err != nil {
				return err
			}

			if !iterWrapper.Meta().CheckValidity() {
				continue
			}
			if !iterWrapper.Meta().CheckPermission(local, internal) {
				continue
			}

			if q.MatchesRecord(iterWrapper) {
				duplicate := make([]byte, len(value))
				copy(duplicate, value)

				newWrapper, err := record.NewRawWrapper(p.name, iterWrapper.DatabaseKey(), duplicate)
				if err != nil {
					return err
				}
				select {
				case <-queryIter.Done:
					return nil
				case queryIter.Next <- newWrapper:
				default:
					select {
					case <-queryIter.Done:
						return nil
					case queryIter.Next <- newWrapper:
					case <-time.After(1 * time.Second):
						return errors.New("query timeout")
					}
				}
			}
		}
		return it.Error()
	}()
	queryIter.Finish(err)
}

// ReadOnly returns whether the database is read only.
func (p *Pebble) ReadOnly() bool {
	return false
}

// Injected returns whether the database is injected.
func (p *Pebble) Injected() bool {
	return false
}

// MaintainRecordStates maintains records states in the database.
func (p *Pebble) MaintainRecordStates(ctx context.Context, purgeDeletedBefore time.Time, shadowDelete bool) error {
	if err := p.rLockWritable(); err != nil {
		return err
	}
	defer p.closeLock.RUnlock()

	now := time.Now().Unix()
	purgeThreshold := purgeDeletedBefore.Unix()

	it, err := p.newPrefixIter(nil)
	if err != nil {
		return err
	}
	defer func() {
		_ = it.Close()
	}()

	b := p.db.NewBatch()
	defer p.closeBatch(b)

	for it.First(); it.Valid(); it.Next() {
		select {
		case <-ctx.Done():
			return p.commit(b)
		default:
		}

		value, err := it.ValueAndErr()
		if err != nil {
			return err
		}

		wrapper, err := record.NewRawWrapper(p.name, string(it.Key()), value)
		if err != nil {
			return err
		}

		meta := wrapper.Meta()
		switch {
		case meta.Deleted == 0 && meta.Expires > 0 && meta.Expires < now:
			if shadowDelete {
				meta.Deleted = meta.Expires
				deleted, err := wrapper.MarshalRecord(wrapper)
				if err != nil {
					return err
				}
				err = b.Set(it.Key(), deleted, nil)
				if err != nil {
					return err
				}
				break
			}

			// Immediately delete expired entries if shadowDelete is disabled.
			fallthrough
		case meta.Deleted > 0 && (!shadowDelete || meta.Deleted < purgeThreshold):
			err = b.Delete(it.Key(), nil)
			if err != nil {
				return err
			}
		}

		_, err = p.commitIfFull(b)
		if err != nil {
			return err
		}
	}
	if err := it.Error(); err != nil {
		return err
	}

	return p.commit(b)
}

// Purge deletes all records that match the given query. It returns the number of successful deletes and an error.
func (p *Pebble) Purge(ctx context.Context, q *query.Query, local, internal, shadowDelete bool) (int, error) {
	return p.purge(ctx, q.DatabaseKeyPrefix(), local, internal, shadowDelete, func(r *record.Wrapper) bool {
		return q.MatchesRecord(r)
	})
}

// PurgeOlderThan deletes all records last updated before the given time. It returns the number of successful deletes and an error.
func (p *Pebble) PurgeOlderThan(ctx context.Context, prefix string, purgeBefore time.Time, local, internal, shadowDelete bool) (int, error) {
	before := purgeBefore.Unix()
	return p.purge(ctx, prefix, local, internal, shadowDelete, func(r *record.Wrapper) bool {
		return r.Meta().Modified < before
	})
}

func (p *Pebble) purge(ctx context.Context, prefix string, local, internal, shadowDelete bool, matches func(*record.Wrapper) bool) (int, error) {
	if err := p.rLockWritable(); err != nil {
		return 0, err
	}
	defer p.closeLock.RUnlock()

	it, err := p.newPrefixIter([]byte(prefix))
	if err != nil {
		return 0, err
	}
	defer func() {
		_ = it.Close()
	}()

	b := p.db.NewBatch()
	defer p.closeBatch(b)

	var cnt, persistedCnt int
	for it.First(); it.Valid(); it.Next() {
		select {
		case <-ctx.Done():
			err = p.commit(b)
			if err != nil {
				return persistedCnt, err
			}
			return cnt, nil
		default:
		}

		value, err := it.ValueAndErr()
		if err != nil {
			return persistedCnt, err
		}

		wrapper, err := record.NewRawWrapper(p.name, string(it.Key()), value)
		if err != nil {
			return persistedCnt, err
		}

		if !wrapper.Meta().CheckPermission(local, internal) {
			continue
		}
		if wrapper.Meta().IsDeleted() {
			continue
		}
		if !matches(wrapper) {
			continue
		}

		if shadowDelete {
			wrapper.Meta().Delete()
			deleted, err := wrapper.MarshalRecord(wrapper)
			if err != nil {
				return persistedCnt, err
			}
			err = b.Set(it.Key(), deleted, nil)
			if err != nil {
				return persistedCnt, err
			}
		} else {
			err = b.Delete(it.Key(), nil)
			if err != nil {
				return persistedCnt, err
			}
		}
		cnt++

		committed, err := p.commitIfFull(b)
		if err != nil {
			return persistedCnt, err
		}
		if committed {
			persistedCnt = cnt
		}
	}

	if err := it.Error(); err != nil {
		return persistedCnt, err
	}

	err = p.commit(b)
	if err != nil {
		return persistedCnt, err
	}
	return cnt, nil
}

// Shutdown shuts down the database.
func (p *Pebble) Shutdown() error {
	// Do not close after a failed write, as writers may be stuck with closeLock
	// held. Do not return an error, as the caller would not close the other databases.
	if p.failed.Load() {
		return nil
	}

	p.closeLock.Lock()
	defer p.closeLock.Unlock()

	if p.closed {
		return nil
	}
	p.closed = true
	openedLock.Lock()
	if opened[p.name] == p {
		delete(opened, p.name)
	}
	openedLock.Unlock()
	return p.db.Close()
}

// commitIfFull commits and resets the batch if it reached batchCommitSize.
// The caller must hold closeLock.
func (p *Pebble) commitIfFull(b *crdb.Batch) (committed bool, err error) {
	if b.Count() < batchCommitSize {
		return false, nil
	}

	if err := p.commit(b); err != nil {
		return false, err
	}
	b.Reset()
	return true, nil
}

// commit commits the batch. The caller must hold closeLock.
func (p *Pebble) commit(b *crdb.Batch) error {
	return p.guard(func() error { return b.Commit(p.write) })
}

func (p *Pebble) lockedCommitIfFull(b *crdb.Batch) error {
	if b.Count() < batchCommitSize {
		return nil
	}
	if err := p.rLockWritable(); err != nil {
		return err
	}
	defer p.closeLock.RUnlock()

	_, err := p.commitIfFull(b)
	return err
}

func (p *Pebble) lockedCommit(b *crdb.Batch) error {
	if err := p.rLockWritable(); err != nil {
		return err
	}
	defer p.closeLock.RUnlock()

	return p.commit(b)
}

// newPrefixIter returns an iterator over all keys with the given prefix.
// Changes made while iterating are not visible to it.
func (p *Pebble) newPrefixIter(prefix []byte) (*crdb.Iterator, error) {
	if len(prefix) == 0 {
		return p.db.NewIter(nil)
	}

	return p.db.NewIter(&crdb.IterOptions{
		LowerBound: prefix,
		UpperBound: prefixUpperBound(prefix),
	})
}

// prefixUpperBound returns the first key after all keys with the given prefix,
// or nil if there is none.
func prefixUpperBound(prefix []byte) []byte {
	for i := len(prefix) - 1; i >= 0; i-- {
		if prefix[i] < 0xFF {
			upper := make([]byte, i+1)
			copy(upper, prefix)
			upper[i]++
			return upper
		}
	}
	return nil
}

// logger forwards pebble log messages to the Portmaster log.
type logger struct {
	name string
}

func (l *logger) Infof(format string, args ...any) {
	log.Debugf("database: pebble %s: %s", l.name, fmt.Sprintf(format, args...))
}

func (l *logger) Errorf(format string, args ...any) {
	log.Errorf("database: pebble %s: %s", l.name, fmt.Sprintf(format, args...))
}

// Fatalf must not return. Panics of writes are handled by recoverWrite, but
// panics of background jobs, such as a failed manifest sync, end the process.
func (l *logger) Fatalf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	log.Criticalf("database: pebble %s: %s", l.name, msg)
	panic("pebble " + l.name + ": " + msg)
}
