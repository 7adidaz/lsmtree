package memtable

import (
	"testing"

	"main/keys"
)

func TestSkipListIterator(t *testing.T) {
	list := NewSkipList()
	for _, k := range []uint32{5, 1, 3} {
		list.Put(keys.NewIntKey(k), []byte{byte(k)})
	}
	it := list.NewIterator()
	defer it.Close()

	cases := []struct {
		name string
		seek func()
		want []uint32
	}{
		{"first", it.SeekToFirst, []uint32{1, 3, 5}},
		{"exact", func() { it.Seek(keys.NewIntKey(3)) }, []uint32{3, 5}},
		{"between", func() { it.Seek(keys.NewIntKey(2)) }, []uint32{3, 5}},
		{"past the end", func() { it.Seek(keys.NewIntKey(9)) }, nil},
	}
	for _, c := range cases {
		c.seek()
		for _, k := range c.want {
			if !it.Valid() || it.Key().Compare(keys.NewIntKey(k)) != 0 || it.Payload()[0] != byte(k) {
				t.Fatalf("%s: want key %d", c.name, k)
			}
			it.Next()
		}
		if it.Valid() {
			t.Errorf("%s: extra key %v", c.name, it.Key())
		}
	}
}
