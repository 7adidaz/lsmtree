package memtable

import (
	"main/interfaces"
)

type MemTable struct {
	tree MemTableImplementation
}

type Entry struct {
	Key   interfaces.Comparable
	Value []byte
}

func NewMemTable(impl MemTableImplementation) *MemTable {
	return &MemTable{tree: impl}
}

type MemTableImplementation interface {
	Get(key interfaces.Comparable) ([]byte, bool)
	Put(key interfaces.Comparable, val []byte)
	Floor(key interfaces.Comparable) ([]byte, bool)
	Higher(key interfaces.Comparable) ([]byte, bool)
	Clear()
	Size() uint32
	Len() int
	ToKVs() []*Entry
	NewIterator() interfaces.Iterator
}

func (t *MemTable) Get(key interfaces.Comparable) ([]byte, bool) {
	return t.tree.Get(key)
}

func (t *MemTable) Put(key interfaces.Comparable, val []byte) {
	t.tree.Put(key, val)
}

func (t *MemTable) Size() uint32 {
	return t.tree.Size()
}

func (t *MemTable) Len() int {
	return t.tree.Len()
}

func (t *MemTable) ToKVs() []*Entry {
	return t.tree.ToKVs()
}

func (t *MemTable) NewIterator() interfaces.Iterator {
	return t.tree.NewIterator()
}

func (t *MemTable) Clear() {
	t.tree.Clear()
}
