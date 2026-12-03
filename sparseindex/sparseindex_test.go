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

func TestSealKeepsMaxKeyOutOfBlocks(t *testing.T) {
	written := New()
	written.Put(keys.NewIntKey(1), BlockHandle{Start: 0, Size: 40})
	written.Put(keys.NewIntKey(5), BlockHandle{Start: 40, Size: 20})
	written.Seal(keys.NewIntKey(5), 60) // the last block holds one entry

	read, err := FromBytes(written.ToBytes())
	if err != nil {
		t.Fatal(err)
	}

	for name, s := range map[string]*SparseIndex{"written": written, "read": read} {
		if s.Len() != 2 || len(s.Handles()) != 2 {
			t.Errorf("%s: %d blocks (%d handles), want 2", name, s.Len(), len(s.Handles()))
		}
		if s.MinKey().Compare(keys.NewIntKey(1)) != 0 || s.MaxKey().Compare(keys.NewIntKey(5)) != 0 {
			t.Errorf("%s: bounds [%v, %v], want [1, 5]", name, s.MinKey(), s.MaxKey())
		}
		for _, k := range []uint32{5, 9} {
			if h, ok := s.Floor(keys.NewIntKey(k)); !ok || h.Start != 40 || h.Size != 20 {
				t.Errorf("%s: floor(%d) = %+v (%v), want the last block", name, k, h, ok)
			}
		}
	}
}

func TestFromBytesRejectsMisplacedEndHandle(t *testing.T) {
	alone := New()
	alone.Seal(keys.NewIntKey(1), 0)
	if _, err := FromBytes(alone.ToBytes()); err == nil {
		t.Error("FromBytes accepted an end handle without blocks")
	}

	early := New()
	early.Put(keys.NewIntKey(1), BlockHandle{Start: 0, Size: 40})
	early.Seal(keys.NewIntKey(3), 40)
	early.Put(keys.NewIntKey(5), BlockHandle{Start: 40, Size: 20})
	if _, err := FromBytes(early.ToBytes()); err == nil {
		t.Error("FromBytes accepted a handle after the end handle")
	}
}
