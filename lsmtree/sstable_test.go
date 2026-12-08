package lsmtree

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"main/bloomfilter"
	"main/corrupttest"
	"main/keys"
	"main/memtable"
	"main/sparseindex"
)

func TestWriteBlocks(t *testing.T) {
	mt := memtable.NewMemTable(memtable.NewAVLTree())
	mt.Put(keys.NewIntKey(1), []byte("value1"))
	mt.Put(keys.NewIntKey(2), []byte("value2"))
	mt.Put(keys.NewIntKey(1), []byte{0x7f})

	// sampling 2 keeps both entries in one block
	data := writeBlocks(mt.ToKVs(), bloomfilter.NewBloomFilter(2, 0.01), sparseindex.New(), 2)

	//  frame: crc32c |payload len| payload (entries in record.WriteEntry's layout)
	//  89a5b50a      |00000019   | 0000000001000000017f00000000020000000676616c756532
	expected := "89a5b50a000000190000000001000000017f00000000020000000676616c756532"
	if hex.EncodeToString(data) != expected {
		t.Errorf("Output of the flush doesn't match expected value")
	}
}

func TestWriteBlocksIndexesBlockStarts(t *testing.T) {
	mt := memtable.NewMemTable(memtable.NewAVLTree())
	mt.Put(keys.NewIntKey(1), []byte{0x7f})
	mt.Put(keys.NewIntKey(2), []byte("value2"))

	index := sparseindex.New()
	writeBlocks(mt.ToKVs(), bloomfilter.NewBloomFilter(2, 0.01), index, 1)

	// block 1 is an 8-byte frame header plus one 10-byte record,
	// so key 2's block starts at offset 18
	for key, want := range map[uint32]int{1: 0, 2: 18} {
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

	buf := new(bytes.Buffer)
	_, written, err := writeSSTable(buf, entries, sstableOptions{sparsityFactor: 3, falsePositiveRate: 0.01})
	if err != nil {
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

	first, last := entries[0].Key, entries[len(entries)-1].Key
	if table.minKey == nil || table.minKey.Compare(first) != 0 {
		t.Errorf("minKey = %v, want %v", table.minKey, first)
	}
	if table.maxKey == nil || table.maxKey.Compare(last) != 0 {
		t.Errorf("maxKey = %v, want %v", table.maxKey, last)
	}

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

		payload, err := table.Find(k, &readStats{})
		if err != nil {
			t.Fatalf("Find failed for key %d: %v", i, err)
		}
		if len(payload) != i*50+1 {
			t.Errorf("Find for key %d returned %d bytes, want %d", i, len(payload), i*50+1)
		}
	}
}

func TestWriteSSTableRejectsEmpty(t *testing.T) {
	_, _, err := writeSSTable(new(bytes.Buffer), nil, sstableOptions{sparsityFactor: 3, falsePositiveRate: 0.01})
	if err == nil {
		t.Error("writeSSTable accepted an empty table")
	}
}

// A flip anywhere must surface as an error, never as a wrong answer.
func TestSSTableDetectsCorruption(t *testing.T) {
	mt := memtable.NewMemTable(memtable.NewAVLTree())
	for i := range 10 {
		mt.Put(keys.NewStringKey(fmt.Sprintf("key-%d", i)), []byte{byte(i)})
	}
	entries := mt.ToKVs()

	buf := new(bytes.Buffer)
	if _, _, err := writeSSTable(buf, entries, sstableOptions{sparsityFactor: 3, falsePositiveRate: 0.01}); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(t.TempDir(), fileName(sstablePrefix, 1, ""))
	corrupttest.DetectsBitFlips(t, buf.Bytes(), func(data []byte) error {
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		table, err := loadSSTable(path, 1)
		if err != nil {
			return err
		}
		defer table.Close()

		for _, entry := range entries {
			if _, err := table.Find(entry.Key, &readStats{}); err != nil {
				return err
			}
		}
		return nil
	})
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
	if err := os.WriteFile(path, make([]byte, footerSize), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadSSTable(path, 1); err == nil {
		t.Error("loadSSTable accepted an unknown format version")
	}
}
