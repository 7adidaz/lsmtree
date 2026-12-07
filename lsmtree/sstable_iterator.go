package lsmtree

import (
	"fmt"

	"main/interfaces"
	"main/sparseindex"
)

type sstableIterator struct {
	table    *SSTable
	handles  []sparseindex.BlockHandle
	blockIdx int
	block    *blockIterator
	err      error
}

func (t *SSTable) newIterator() *sstableIterator {
	return &sstableIterator{table: t, handles: t.sparseIndex.Handles()}
}

func (it *sstableIterator) SeekToFirst() {
	it.err = nil
	if it.loadBlock(0) {
		it.block.SeekToFirst()
	}
}

func (it *sstableIterator) loadBlock(idx int) bool {
	it.block = nil
	if idx >= len(it.handles) {
		return false
	}

	h := it.handles[idx]
	buf, err := readFrameAt(it.table.file, int64(h.Start), int64(h.Size))
	if err != nil {
		it.err = it.wrap(h, err)
		return false
	}

	it.blockIdx = idx
	it.block = newBlockIterator(buf)
	return true
}

func (it *sstableIterator) Seek(key interfaces.Comparable) {
	it.err = nil
	i := max(it.table.sparseIndex.FloorIndex(key), 0)

	if !it.loadBlock(i) {
		return
	}

	it.block.Seek(key)
	if !it.block.Valid() && it.block.Err() == nil {
		if it.loadBlock(i + 1) {
			it.block.SeekToFirst()
		}
	}
}

func (it *sstableIterator) Next() {
	it.block.Next()
	if !it.block.Valid() && it.block.Err() == nil {
		if it.loadBlock(it.blockIdx + 1) {
			it.block.SeekToFirst()
		}
	}
}

func (it *sstableIterator) Valid() bool {
	return it.block != nil && it.block.Valid()
}

func (it *sstableIterator) Key() interfaces.Comparable {
	return it.block.Key()
}

func (it *sstableIterator) Payload() []byte {
	return it.block.Payload()
}

func (it *sstableIterator) Err() error {
	if it.err != nil {
		return it.err
	}
	if it.block != nil && it.block.Err() != nil {
		return it.wrap(it.handles[it.blockIdx], it.block.Err())
	}
	return nil
}

func (it *sstableIterator) wrap(h sparseindex.BlockHandle, err error) error {
	return fmt.Errorf("sstable %s: block at %d: %w", it.table.dataLocation, h.Start, err)
}

// Close does not close the table's file: the SSTable owns it.
func (it *sstableIterator) Close() error {
	if it.block != nil {
		it.block.Close()
		it.block = nil
	}
	it.handles = nil
	return nil
}
