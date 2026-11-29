package lsmtree

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"testing"

	"main/keys"
	"main/memtable"
	"main/sparseindex"
)

func TestEncodeSSTable(t *testing.T) {
	mt := memtable.NewMemTable(memtable.NewAVLTree())
	mt.Put(keys.NewIntKey(1), []byte("value1"))
	mt.Put(keys.NewIntKey(2), []byte("value2"))
	mt.Put(keys.NewIntKey(1), []byte{0x7f})

	buf := new(bytes.Buffer)
	if err := encodeSSTable(buf, mt.ToKVs(), nil, nil, 0); err != nil {
		t.Fatal(err)
	}

	//  key->type-value|value len|value|key->type-value|value len|data
	//  (00)00000001   |00000001 |7f   |(00)00000002   |00000006 |76616c756532
	bufExpectedVal := "0000000001000000017f00000000020000000676616c756532"
	if hex.EncodeToString(buf.Bytes()) != bufExpectedVal {
		t.Errorf("Output of the flush doesn't match expected value")
	}
}

func TestScanSSTable(t *testing.T) {
	data, err := hex.DecodeString("0000000001000000017f00000000020000000676616c756532")
	if err != nil {
		t.Fatal(err)
	}

	index := sparseindex.New()
	bloomFilter, err := scanSSTable(bytes.NewReader(data), index, 1, 0.01)
	if err != nil {
		t.Fatal(err)
	}

	// the first record is 10 bytes, so key 2 starts at offset 10
	for key, want := range map[uint32]int{1: 0, 2: 10} {
		k := keys.NewIntKey(key)
		if !bloomFilter.Contains(k) {
			t.Errorf("bloom filter is missing key %d", key)
		}
		h, ok := index.Floor(k)
		if !ok || h.Start != want {
			t.Errorf("index handle for key %d = %+v (found %v), want start %d", key, h, ok, want)
		}
	}
}

func TestEncodeThenScanBuildSameIndex(t *testing.T) {
	mt := memtable.NewMemTable(memtable.NewAVLTree())
	for i := range 100 {
		mt.Put(keys.NewStringKey(fmt.Sprintf("key-%03d", i)), bytes.Repeat([]byte("v"), i*50))
	}

	buf := new(bytes.Buffer)
	written := sparseindex.New()
	if err := encodeSSTable(buf, mt.ToKVs(), nil, written, 3); err != nil {
		t.Fatal(err)
	}

	scanned := sparseindex.New()
	if _, err := scanSSTable(bytes.NewReader(buf.Bytes()), scanned, 3, 0.01); err != nil {
		t.Fatal(err)
	}

	if written.Len() != scanned.Len() {
		t.Fatalf("index has %d entries after scan, want %d", scanned.Len(), written.Len())
	}
	for i := range 100 {
		k := keys.NewStringKey(fmt.Sprintf("key-%03d", i))
		want, wantOK := written.Floor(k)
		got, gotOK := scanned.Floor(k)
		if wantOK != gotOK || want.Start != got.Start || want.Size != got.Size {
			t.Errorf("floor handle for key %d differs after scan: got %+v, want %+v", i, got, want)
		}
	}
}
