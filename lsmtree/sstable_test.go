package lsmtree

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"main/bloomfilter"
	"main/keys"
	"main/memtable"
	"main/sparseindex"
)

func TestWriteEntries(t *testing.T) {
	mt := memtable.NewMemTable(memtable.NewAVLTree())
	mt.Put(keys.NewIntKey(1), []byte("value1"))
	mt.Put(keys.NewIntKey(2), []byte("value2"))
	mt.Put(keys.NewIntKey(1), []byte{0x7f})

	data, err := writeEntries(mt.ToKVs(), nil, nil, 0)
	if err != nil {
		t.Fatal(err)
	}

	//  key->type-value|value len|value|key->type-value|value len|data
	//  (00)00000001   |00000001 |7f   |(00)00000002   |00000006 |76616c756532
	expected := "0000000001000000017f00000000020000000676616c756532"
	if hex.EncodeToString(data) != expected {
		t.Errorf("Output of the flush doesn't match expected value")
	}
}

func TestWriteEntriesIndexesBlockStarts(t *testing.T) {
	mt := memtable.NewMemTable(memtable.NewAVLTree())
	mt.Put(keys.NewIntKey(1), []byte{0x7f})
	mt.Put(keys.NewIntKey(2), []byte("value2"))

	index := sparseindex.New()
	if _, err := writeEntries(mt.ToKVs(), nil, index, 1); err != nil {
		t.Fatal(err)
	}

	// the first record is 10 bytes, so key 2 starts at offset 10
	for key, want := range map[uint32]int{1: 0, 2: 10} {
		h, ok := index.Floor(keys.NewIntKey(key))
		if !ok || h.Start != want {
			t.Errorf("index handle for key %d = %+v (found %v), want start %d", key, h, ok, want)
		}
	}
}

func TestWriteThenLoadRebuildsSameState(t *testing.T) {
	mt := memtable.NewMemTable(memtable.NewAVLTree())
	for i := range 100 {
		mt.Put(keys.NewStringKey(fmt.Sprintf("key-%03d", i)), bytes.Repeat([]byte("v"), i*50+1))
	}
	entries := mt.ToKVs()

	written := sparseindex.New()
	bloomFilter := bloomfilter.NewBloomFilter(uint32(len(entries)), 0.01)
	buf := new(bytes.Buffer)
	if err := writeSSTable(buf, entries, bloomFilter, written, 3); err != nil {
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

	for i := range 100 {
		k := keys.NewStringKey(fmt.Sprintf("key-%03d", i))
		if !table.bloomfilter.Contains(k) {
			t.Errorf("bloom filter is missing key %d after open", i)
		}

		want, wantOK := written.Floor(k)
		got, gotOK := table.sparseIndex.Floor(k)
		if wantOK != gotOK || want.Start != got.Start || want.Size != got.Size {
			t.Errorf("floor for key %d = %+v (%v), want %+v (%v)", i, got, gotOK, want, wantOK)
		}

		payload, err := table.Find(k)
		if err != nil {
			t.Fatalf("Find failed for key %d: %v", i, err)
		}
		if len(payload) != i*50+1 {
			t.Errorf("Find for key %d returned %d bytes, want %d", i, len(payload), i*50+1)
		}
	}
}

func TestOpenSSTableRejectsBadFooter(t *testing.T) {
	dir := t.TempDir()

	path := filepath.Join(dir, "truncated")
	if err := os.WriteFile(path, []byte{0x01, 0x02}, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadSSTable(path, 1); err == nil {
		t.Error("loadSSTable accepted a file smaller than the footer")
	}

	path = filepath.Join(dir, "bad-version")
	if err := os.WriteFile(path, make([]byte, 12), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadSSTable(path, 1); err == nil {
		t.Error("loadSSTable accepted an unknown format version")
	}
}
