package sparseindex

import (
	"fmt"
	"testing"

	"main/corrupttest"
	"main/keys"
)

func TestToBytesFromBytesRoundTrip(t *testing.T) {
	written := New()
	for i := range 50 {
		written.Put(keys.NewStringKey(fmt.Sprintf("key-%03d", i*3)), BlockHandle{Start: i * 100, Size: 100})
	}

	read, err := FromBytes(written.ToBytes())
	if err != nil {
		t.Fatal(err)
	}

	if read.Len() != written.Len() {
		t.Fatalf("index has %d entries after round trip, want %d", read.Len(), written.Len())
	}
	for i := range 150 {
		k := keys.NewStringKey(fmt.Sprintf("key-%03d", i))
		want, wantOK := written.Floor(k)
		got, gotOK := read.Floor(k)
		if wantOK != gotOK || want.Start != got.Start || want.Size != got.Size {
			t.Errorf("floor for key-%03d = %+v (%v), want %+v (%v)", i, got, gotOK, want, wantOK)
		}
	}
}

func TestFromBytesRejectsCorruptData(t *testing.T) {
	data := New().ToBytes()
	if len(data) != 0 {
		t.Fatalf("empty index serialized to %d bytes, want 0", len(data))
	}

	full := func() []byte {
		s := New()
		s.Put(keys.NewIntKey(7), BlockHandle{Start: 0, Size: 42})
		s.Put(keys.NewIntKey(9), BlockHandle{Start: 42, Size: 42})
		return s.ToBytes()
	}()

	if _, err := FromBytes(full[:len(full)-3]); err == nil {
		t.Error("FromBytes accepted a truncated record")
	}

	corrupttest.NeverPanics(t, full, func(data []byte) error {
		_, err := FromBytes(data)
		return err
	})
}

func TestFromBytesRejectsUnsortedKeys(t *testing.T) {
	for name, order := range map[string][]uint32{
		"descending": {9, 7},
		"duplicate":  {7, 7},
	} {
		s := New()
		for i, k := range order {
			s.Put(keys.NewIntKey(k), BlockHandle{Start: i * 42, Size: 42})
		}
		if _, err := FromBytes(s.ToBytes()); err == nil {
			t.Errorf("FromBytes accepted %s keys", name)
		}
	}

	mixed := New()
	mixed.Put(keys.NewIntKey(7), BlockHandle{Start: 0, Size: 42})
	mixed.Put(keys.NewStringKey("a"), BlockHandle{Start: 42, Size: 42})
	if _, err := FromBytes(mixed.ToBytes()); err == nil {
		t.Error("FromBytes accepted mixed key types")
	}
}
