package lsmtree

import (
	"maps"
	"path/filepath"
	"testing"
)

func TestManifestAppendThenReplay(t *testing.T) {
	m, err := openManifest(filepath.Join(t.TempDir(), manifestName))
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()

	sets := [][]manifestChange{
		{{op: manifestAdd, id: 1}},
		{{op: manifestAdd, id: 2}},
		{{op: manifestAdd, id: 3, level: 1}, {op: manifestRemove, id: 1}, {op: manifestRemove, id: 2}},
	}
	for _, set := range sets {
		if err := m.Append(set); err != nil {
			t.Fatal(err)
		}
	}

	live, err := m.Replay()
	if err != nil {
		t.Fatal(err)
	}
	if want := map[uint64]uint8{3: 1}; !maps.Equal(live, want) {
		t.Errorf("live = %v, want %v", live, want)
	}
}

func TestManifestReplayTruncatesTornTail(t *testing.T) {
	path := filepath.Join(t.TempDir(), manifestName)
	m, err := openManifest(path)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()

	if err := m.Append([]manifestChange{{op: manifestAdd, id: 1}}); err != nil {
		t.Fatal(err)
	}
	complete := fileSize(t, path)

	// A frame header promising 10 bytes, with none of them written.
	if _, err := m.file.Write([]byte{0, 0, 0, 0, 0, 0, 0, 10}); err != nil {
		t.Fatal(err)
	}

	live, err := m.Replay()
	if err != nil {
		t.Fatal(err)
	}
	if want := map[uint64]uint8{1: 0}; !maps.Equal(live, want) {
		t.Errorf("live = %v, want %v", live, want)
	}
	if got := fileSize(t, path); got != complete {
		t.Errorf("file is %d bytes after replay, want %d", got, complete)
	}
}
