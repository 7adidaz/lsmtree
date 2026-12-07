package lsmtree

import (
	"sort"

	"main/interfaces"
	"main/memtable"
)

// sliceIterator walks a private sorted copy, so writers cannot disturb it.
type sliceIterator struct {
	entries []*memtable.Entry
	pos     int
	err     error
}

// snapshotRange drains and closes src; a failed copy surfaces through Err.
func snapshotRange(src interfaces.Iterator, lo, hi interfaces.Comparable) *sliceIterator {
	var entries []*memtable.Entry
	if lo == nil {
		src.SeekToFirst()
	} else {
		src.Seek(lo)
	}
	for ; src.Valid(); src.Next() {
		if hi != nil && src.Key().Compare(hi) >= 0 {
			break
		}
		entries = append(entries, &memtable.Entry{Key: src.Key(), Value: src.Payload()})
	}
	err := src.Err()
	if closeErr := src.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return &sliceIterator{err: err}
	}
	return &sliceIterator{entries: entries}
}

func (it *sliceIterator) SeekToFirst() {
	it.pos = 0
}

func (it *sliceIterator) Seek(key interfaces.Comparable) {
	it.pos = sort.Search(len(it.entries), func(i int) bool {
		return it.entries[i].Key.Compare(key) >= 0
	})
}

func (it *sliceIterator) Next() {
	it.pos++
}

func (it *sliceIterator) Valid() bool {
	return it.pos < len(it.entries)
}

func (it *sliceIterator) Key() interfaces.Comparable {
	return it.entries[it.pos].Key
}

func (it *sliceIterator) Payload() []byte {
	return it.entries[it.pos].Value
}

func (it *sliceIterator) Err() error {
	return it.err
}

func (it *sliceIterator) Close() error {
	it.entries = nil
	return nil
}
