package lsmtree

import (
	"slices"

	"main/interfaces"
)

// ScanIterator yields the newest version of each live key in [lo, hi).
type ScanIterator struct {
	it  interfaces.Iterator
	hi  interfaces.Comparable
	key interfaces.Comparable
	val []byte
	err error
}

// Scan returns an iterator the caller must Close.
func (l *LSM) Scan(lo, hi interfaces.Comparable) *ScanIterator {
	l.mu.RLock()

	// the active memtable is still mutable: scan a private copy.
	active := snapshotRange(l.active.memTable.NewIterator(), lo, hi)
	iterators := []interfaces.Iterator{active}

	for _, frozenMem := range slices.Backward(l.frozen) {
		iterators = append(iterators, frozenMem.memTable.NewIterator())
	}
	for _, table := range slices.Backward(l.sstables) {
		if overlaps(table, lo, hi) {
			iterators = append(iterators, table.newIterator())
		}
	}
	l.mu.RUnlock()

	it := newMergingIterator(iterators)
	if lo == nil {
		it.SeekToFirst()
	} else {
		it.Seek(lo)
	}
	return &ScanIterator{it: it, hi: hi}
}

func overlaps(t *SSTable, lo, hi interfaces.Comparable) bool {
	if lo != nil && t.maxKey.Compare(lo) < 0 {
		return false
	}
	if hi != nil && t.minKey.Compare(hi) >= 0 {
		return false
	}
	return true
}

// Next returns false at the end of the range or on error: check Err.
func (s *ScanIterator) Next() bool {
	for {
		if !s.it.Valid() {
			s.err = s.it.Err()
			return false
		}

		key := s.it.Key()
		if s.hi != nil && key.Compare(s.hi) >= 0 {
			return false
		}

		val, found, err := resolve(s.it.Payload())
		if err != nil {
			s.err = err
			return false
		}

		// older versions of key follow the newest one.
		s.it.Next()
		for s.it.Valid() && s.it.Key().Compare(key) == 0 {
			s.it.Next()
		}

		if !found {
			continue
		}

		s.key = key
		s.val = val
		return true
	}
}

func (s *ScanIterator) Key() interfaces.Comparable {
	return s.key
}

func (s *ScanIterator) Value() []byte {
	return s.val
}

func (s *ScanIterator) Err() error {
	return s.err
}

func (s *ScanIterator) Close() error {
	return s.it.Close()
}
