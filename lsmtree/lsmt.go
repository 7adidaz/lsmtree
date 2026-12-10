package lsmtree

import (
	"cmp"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"fmt"
	"log"
	"main/interfaces"
	"main/record"
)

const (
	maxFrozen       = 4
	maxFlushRetries = 5
)

type LSM struct {
	mu   sync.RWMutex
	opts sstableOptions

	nextID      uint64
	active      *loggedMemtable
	frozen      []*loggedMemtable
	flushCh     chan *loggedMemtable
	flusherDone chan struct{}
	flushErr    error

	dataPath string
	sstables []*SSTable
	manifest *Manifest

	stats readStats
}

func NewLSMTree(dataPath string, maxMemtableBytes uint32, sparsityFactor uint32, falsePositiveRate float64) (*LSM, error) {
	if sparsityFactor == 0 {
		return nil, errors.New("lsmtree: sparsityFactor must be >= 1 (1 = index every key)")
	}
	if falsePositiveRate <= 0 || falsePositiveRate >= 1 {
		return nil, errors.New("lsmtree: falsePositiveRate must be between 0 and 1 (exclusive)")
	}

	if err := os.MkdirAll(dataPath, 0o755); err != nil {
		return nil, err
	}

	lsm := &LSM{
		mu: sync.RWMutex{},
		opts: sstableOptions{
			maxMemtableBytes:  maxMemtableBytes,
			sparsityFactor:    sparsityFactor,
			falsePositiveRate: falsePositiveRate,
		},

		frozen:      []*loggedMemtable{},
		flushCh:     make(chan *loggedMemtable, maxFrozen),
		flusherDone: make(chan struct{}),
		flushErr:    nil,

		dataPath: dataPath,
		sstables: []*SSTable{},
	}

	if err := lsm.recover(); err != nil {
		lsm.closeWALs()
		lsm.closeSSTables()
		lsm.closeManifest()
		return nil, err
	}

	go lsm.runFlusher()
	return lsm, nil
}

func (l *LSM) recover() error {
	if err := l.loadManifest(l.dataPath); err != nil {
		return err
	}

	walIDs, err := l.loadLoggedMemtables(l.dataPath)
	if err != nil {
		return err
	}

	if err := l.loadSSTables(l.dataPath, walIDs); err != nil {
		return err
	}
	for _, lm := range slices.Clone(l.frozen) {
		if err := l.flush(lm); err != nil {
			return err
		}
	}

	l.nextID, err = nextFreeID(l.dataPath)
	if err != nil {
		return err
	}

	l.active, err = l.nextLoggedMemtable()
	return err
}

func (l *LSM) loadManifest(dataPath string) error {
	manifest, err := openManifest(filepath.Join(dataPath, manifestName))
	if err != nil {
		return err
	}
	l.manifest = manifest
	return syncDir(dataPath)
}

func (l *LSM) loadLoggedMemtables(dataPath string) ([]uint64, error) {
	paths, err := walFiles(dataPath)
	if err != nil {
		return nil, err
	}

	ids := make([]uint64, 0, len(paths))
	for _, path := range paths {
		lm, err := openLoggedMemtable(path)
		if err != nil {
			return nil, err
		}

		if lm.memTable.Size() == 0 {
			if err := lm.wal.Remove(); err != nil {
				return nil, err
			}
			continue
		}

		fmt.Printf("Replayed WAL from %s\n", path)
		l.frozen = append(l.frozen, lm)
		ids = append(ids, lm.id)
	}

	return ids, nil
}

func (l *LSM) loadSSTables(dataPath string, skip []uint64) error {
	if err := removeTmpFiles(dataPath); err != nil {
		return err
	}

	live, err := l.manifest.Replay()
	if err != nil {
		return err
	}

	for _, id := range slices.Sorted(maps.Keys(live)) {
		if slices.Contains(skip, id) {
			continue
		}

		path := filepath.Join(dataPath, fileName(sstablePrefix, id, ""))
		table, err := loadSSTable(path, id)
		if err != nil {
			return err
		}

		fmt.Printf("Loaded SSTable from %s\n", path)
		l.sstables = append(l.sstables, table)
	}

	return removeUnlistedSSTables(dataPath, live)
}

// tables snapshots the SSTable list; valid after unlock because
// flush never mutates the slice in place.
func (l *LSM) tables() []*SSTable {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.sstables
}

func (l *LSM) Get(key interfaces.Comparable) ([]byte, bool, error) {
	l.mu.RLock()
	l.stats.gets.Add(1)
	if payload, found := l.active.memTable.Get(key); found {
		l.stats.memtableHits.Add(1)
		l.mu.RUnlock()
		return resolve(payload)
	}

	for _, lm := range slices.Backward(l.frozen) {
		if payload, found := lm.memTable.Get(key); found {
			l.stats.memtableHits.Add(1)
			l.mu.RUnlock()
			return resolve(payload)
		}
	}

	sstables := l.sstables
	l.mu.RUnlock()
	for _, table := range slices.Backward(sstables) {
		payload, err := table.Find(key, &l.stats)
		if err != nil {
			return nil, false, err
		}
		if payload != nil {
			return resolve(payload)
		}
	}
	return nil, false, nil
}

// resolve is the only place that decodes a payload or reads a record type.
func resolve(payload []byte) ([]byte, bool, error) {
	rec, err := record.Parse(payload)
	if err != nil {
		return nil, false, err
	}
	if rec.Type == record.RecordTombstone {
		return nil, false, nil
	}
	return rec.Value, true, nil
}

func (l *LSM) Put(key interfaces.Comparable, val []byte) error {
	rec := &record.Record{Type: record.RecordValue, Value: val}
	return l.put(key, rec.ToBytes())
}

func (l *LSM) Delete(key interfaces.Comparable) error {
	rec := &record.Record{Type: record.RecordTombstone}
	return l.put(key, rec.ToBytes())
}

func (l *LSM) put(key interfaces.Comparable, payload []byte) error {
	l.mu.Lock()

	if l.flushErr != nil {
		l.mu.Unlock()
		return l.flushErr
	}

	if err := l.active.wal.Append(key, payload); err != nil {
		l.mu.Unlock()
		return err
	}

	l.active.memTable.Put(key, payload)
	if l.active.memTable.Size() < l.opts.maxMemtableBytes {
		l.mu.Unlock()
		return nil
	}

	frozen, err := l.freeze()
	l.mu.Unlock()
	if err != nil {
		return err
	}

	l.flushCh <- frozen
	return nil
}

func (l *LSM) freeze() (*loggedMemtable, error) {
	next, err := l.nextLoggedMemtable()
	if err != nil {
		return nil, err
	}

	frozen := l.active
	l.frozen = append(l.frozen, frozen)
	l.active = next
	return frozen, nil
}

func (l *LSM) nextLoggedMemtable() (*loggedMemtable, error) {
	id := l.nextID
	l.nextID++
	return newLoggedMemtable(l.dataPath, id)
}

func (l *LSM) runFlusher() {
	defer close(l.flusherDone)
	for lm := range l.flushCh {
		attempt, delay := 0, 100*time.Millisecond
		for {
			err := l.flush(lm)
			if err == nil {
				break
			}

			log.Printf("lsmtree: flushing memtable %d (attempt %d): %v", lm.id, attempt+1, err)
			if attempt == maxFlushRetries {
				l.mu.Lock()
				l.flushErr = fmt.Errorf("lsmtree: flushing memtable %d: %w", lm.id, err)
				l.mu.Unlock()
				break
			}

			time.Sleep(delay)
			attempt, delay = attempt+1, delay*2
		}
	}
}

// flush is safe to retry: an already-saved SSTable is not saved again.
func (l *LSM) flush(lm *loggedMemtable) error {
	byID := func(t *SSTable, id uint64) int { return cmp.Compare(t.id, id) }

	l.mu.RLock()
	_, saved := slices.BinarySearchFunc(l.sstables, lm.id, byID)
	l.mu.RUnlock()
	if saved {
		return lm.discard()
	}

	table, err := saveSSTable(l.dataPath, lm.id, lm.memTable, l.opts)
	if err != nil {
		return err
	}

	if err := l.manifest.Append([]manifestChange{{op: manifestAdd, id: table.id, level: 0}}); err != nil {
		return err
	}

	l.mu.Lock()
	// Insert by ID (flushes finish out of order); Clip keeps readers' snapshots intact.
	i, _ := slices.BinarySearchFunc(l.sstables, table.id, byID)
	l.sstables = slices.Insert(slices.Clip(l.sstables), i, table)
	l.frozen = slices.DeleteFunc(l.frozen, func(other *loggedMemtable) bool { return other == lm })
	l.mu.Unlock()

	return lm.discard()
}

// Close releases all file handles; no Gets during or after it.
func (l *LSM) Close() error {
	close(l.flushCh)
	<-l.flusherDone

	l.mu.Lock()
	defer l.mu.Unlock()

	return errors.Join(l.closeWALs(), l.closeSSTables(), l.closeManifest())
}

func (l *LSM) closeManifest() error {
	if l.manifest == nil {
		return nil
	}
	return l.manifest.Close()
}

func (l *LSM) closeSSTables() error {
	var errs []error
	for _, t := range l.sstables {
		errs = append(errs, t.Close())
	}
	return errors.Join(errs...)
}

func (l *LSM) closeWALs() error {
	var errs []error
	if l.active != nil {
		errs = append(errs, l.active.close())
	}
	for _, lm := range l.frozen {
		errs = append(errs, lm.close())
	}
	return errors.Join(errs...)
}
