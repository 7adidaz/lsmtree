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
