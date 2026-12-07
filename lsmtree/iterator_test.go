package lsmtree

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"main/interfaces"
	"main/keys"
	"main/memtable"
	"main/record"
)

func intEntries(ks ...uint32) []*memtable.Entry {
	var entries []*memtable.Entry
	for _, k := range ks {
		entries = append(entries, &memtable.Entry{Key: keys.NewIntKey(k), Value: []byte{byte(k)}})
	}
	return entries
}

func expectKeys(t *testing.T, name string, it interfaces.Iterator, want ...uint32) {
	t.Helper()
	for _, k := range want {
		if !it.Valid() {
			t.Fatalf("%s: ended before key %d (err %v)", name, k, it.Err())
		}
		if it.Key().Compare(keys.NewIntKey(k)) != 0 {
			t.Fatalf("%s: got key %v, want %d", name, it.Key(), k)
		}
		it.Next()
	}
	if it.Valid() {
		t.Errorf("%s: extra key %v", name, it.Key())
	}
	if err := it.Err(); err != nil {
		t.Errorf("%s: %v", name, err)
	}
}

func TestBlockIterator(t *testing.T) {
	block := new(bytes.Buffer)
	for _, e := range intEntries(1, 3, 5) {
		if err := record.WriteEntry(block, e.Key, e.Value); err != nil {
			t.Fatal(err)
		}
	}
	it := newBlockIterator(block.Bytes())
	defer it.Close()

	it.SeekToFirst()
	expectKeys(t, "first", it, 1, 3, 5)
	it.Seek(keys.NewIntKey(3))
	expectKeys(t, "exact", it, 3, 5)
	it.Seek(keys.NewIntKey(4))
	expectKeys(t, "between", it, 5)
	it.Seek(keys.NewIntKey(9))
	expectKeys(t, "past the end", it)
}

func TestSSTableIterator(t *testing.T) {
	// sampling 3 gives blocks (0 2 4) (6 8 10) (12 14 16) (18)
	buf := new(bytes.Buffer)
	opts := sstableOptions{sparsityFactor: 3, falsePositiveRate: 0.01}
	if _, _, err := writeSSTable(buf, intEntries(0, 2, 4, 6, 8, 10, 12, 14, 16, 18), opts); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), fileName(sstablePrefix, 1, ""))
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	table, err := loadSSTable(path, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer table.Close()

	it := table.newIterator()
	defer it.Close()

	it.SeekToFirst()
	expectKeys(t, "first", it, 0, 2, 4, 6, 8, 10, 12, 14, 16, 18)
	it.Seek(keys.NewIntKey(12))
	expectKeys(t, "block start", it, 12, 14, 16, 18)
	it.Seek(keys.NewIntKey(7))
	expectKeys(t, "inside a block", it, 8, 10, 12, 14, 16, 18)
	it.Seek(keys.NewIntKey(5))
	expectKeys(t, "between blocks", it, 6, 8, 10, 12, 14, 16, 18)
	it.Seek(keys.NewIntKey(99))
	expectKeys(t, "past the end", it)
}
