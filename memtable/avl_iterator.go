package memtable

import "main/interfaces"

// AVLIterator walks a sorted copy taken at creation, so rotations cannot move it.
type AVLIterator struct {
	entries []*Entry
	pos     int
}

func (t *AVLTree) NewIterator() interfaces.Iterator {
	return &AVLIterator{entries: t.ToKVs()}
}

func (it *AVLIterator) SeekToFirst() {
	panic("TODO")
}

func (it *AVLIterator) Seek(key interfaces.Comparable) {
	panic("TODO")
}

func (it *AVLIterator) Next() {
	panic("TODO")
}

func (it *AVLIterator) Valid() bool {
	panic("TODO")
}

func (it *AVLIterator) Key() interfaces.Comparable {
	panic("TODO")
}

func (it *AVLIterator) Payload() []byte {
	panic("TODO")
}

func (it *AVLIterator) Err() error {
	return nil
}

func (it *AVLIterator) Close() error {
	return nil
}
