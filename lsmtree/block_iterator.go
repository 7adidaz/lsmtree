package lsmtree

import (
	"bytes"
	"errors"
	"io"

	"main/interfaces"
	"main/record"
)

type blockIterator struct {
	block   []byte
	r       *bytes.Reader
	key     interfaces.Comparable
	payload []byte
	valid   bool
	err     error
}

func newBlockIterator(block []byte) *blockIterator {
	return &blockIterator{block: block, r: bytes.NewReader(block)}
}

func (it *blockIterator) SeekToFirst() {
	it.err = nil
	it.r.Reset(it.block)
	it.Next()
}

func (it *blockIterator) Seek(key interfaces.Comparable) {
	it.SeekToFirst()
	for it.valid && it.key.Compare(key) < 0 {
		it.Next()
	}
}

func (it *blockIterator) Next() {
	key, payload, err := record.ReadEntry(it.r)
	if err == nil {
		it.key, it.payload, it.valid = key, payload, true
		return
	}

	it.valid = false
	if !errors.Is(err, io.EOF) {
		it.err = err
	}
}

func (it *blockIterator) Valid() bool {
	return it.valid
}

func (it *blockIterator) Key() interfaces.Comparable {
	return it.key
}

func (it *blockIterator) Payload() []byte {
	return it.payload
}

func (it *blockIterator) Err() error {
	return it.err
}

func (it *blockIterator) Close() error {
	it.block = nil
	it.key = nil
	it.payload = nil
	it.valid = false
	it.r.Reset(nil)
	return nil
}
