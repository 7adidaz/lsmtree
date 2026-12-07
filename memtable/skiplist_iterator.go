package memtable

import "main/interfaces"

type SkipListIterator struct {
	list *SkipList
	node *skipNode
}

func (s *SkipList) NewIterator() interfaces.Iterator {
	return &SkipListIterator{list: s}
}

func (it *SkipListIterator) SeekToFirst() {
	it.node = it.list.head.next[0]
}

func (it *SkipListIterator) Seek(key interfaces.Comparable) {
	it.node = it.list.find(key)[0].next[0]
}

func (it *SkipListIterator) Next() {
	it.node = it.node.next[0]
}

func (it *SkipListIterator) Valid() bool {
	return it.node != nil
}

func (it *SkipListIterator) Key() interfaces.Comparable {
	return it.node.key
}

func (it *SkipListIterator) Payload() []byte {
	return it.node.data
}

func (it *SkipListIterator) Err() error {
	return nil
}

func (it *SkipListIterator) Close() error {
	it.list = nil
	it.node = nil
	return nil
}
