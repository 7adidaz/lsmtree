package lsmtree

import "main/interfaces"

type mergingIterator struct {
	children []interfaces.Iterator // newest source first: on a key tie the earlier child wins
	current  interfaces.Iterator   // child holding the smallest key, nil when exhausted
	err      error
}

func newMergingIterator(children []interfaces.Iterator) *mergingIterator {
	return &mergingIterator{children: children}
}

func (it *mergingIterator) SeekToFirst() {
	it.err = nil
	for _, ch := range it.children {
		ch.SeekToFirst()
	}
	it.findSmallest()
}

func (it *mergingIterator) Seek(key interfaces.Comparable) {
	it.err = nil
	for _, ch := range it.children {
		ch.Seek(key)
	}
	it.findSmallest()
}

func (it *mergingIterator) findSmallest() {
	it.current = nil
	for _, child := range it.children {
		if !child.Valid() {
			if err := child.Err(); err != nil {
				it.err = err
				it.current = nil
				return
			}
			continue
		}

		if it.current == nil || child.Key().Compare(it.current.Key()) < 0 {
			it.current = child
		}
	}
}

func (it *mergingIterator) Next() {
	it.current.Next()
	it.findSmallest()
}

func (it *mergingIterator) Valid() bool {
	return it.current != nil
}

func (it *mergingIterator) Key() interfaces.Comparable {
	return it.current.Key()
}

func (it *mergingIterator) Payload() []byte {
	return it.current.Payload()
}

func (it *mergingIterator) Err() error {
	return it.err
}

func (it *mergingIterator) Close() error {
	it.current = nil
	var first error
	for _, child := range it.children {
		if err := child.Close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}
