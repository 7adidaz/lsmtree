package lsmtree

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"main/corrupttest"
)

func testFrame(t *testing.T) (frame, payload []byte) {
	t.Helper()
	payload = []byte("some payload")
	buf := new(bytes.Buffer)
	if err := writeFrame(buf, payload); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes(), payload
}

func TestFrameRoundTrip(t *testing.T) {
	frame, payload := testFrame(t)

	readers := map[string]func() ([]byte, error){
		"verifyFrame": func() ([]byte, error) { return verifyFrame(frame) },
		"readFrame":   func() ([]byte, error) { return readFrame(bytes.NewReader(frame)) },
		"readFrameAt": func() ([]byte, error) { return readFrameAt(bytes.NewReader(frame), 0, int64(len(frame))) },
	}
	for name, read := range readers {
		got, err := read()
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if !bytes.Equal(got, payload) {
			t.Errorf("%s returned %q, want %q", name, got, payload)
		}
	}
}

func TestFrameDetectsCorruption(t *testing.T) {
	frame, _ := testFrame(t)

	decoders := map[string]corrupttest.Decode{
		"verifyFrame": func(data []byte) error {
			_, err := verifyFrame(data)
			return err
		},
		"readFrame": func(data []byte) error {
			_, err := readFrame(bytes.NewReader(data))
			return err
		},
	}
	for name, decode := range decoders {
		t.Run(name, func(t *testing.T) {
			corrupttest.DetectsBitFlips(t, frame, decode)
			corrupttest.DetectsTruncation(t, frame, decode)
		})
	}
}

func TestReadFrameTornTail(t *testing.T) {
	frame, _ := testFrame(t)

	if _, err := readFrame(bytes.NewReader(nil)); err != io.EOF {
		t.Errorf("empty input: got %v, want io.EOF", err)
	}
	for n := 1; n < len(frame); n++ {
		if _, err := readFrame(bytes.NewReader(frame[:n])); !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Errorf("%d of %d bytes: got %v, want io.ErrUnexpectedEOF", n, len(frame), err)
		}
	}
}

// failingFile fails every write after the first n.
type failingFile struct {
	*os.File
	n int
}

func (f *failingFile) Write(p []byte) (int, error) {
	if f.n == 0 {
		return 0, errors.New("write failed")
	}
	f.n--
	return f.File.Write(p)
}

func TestAppendFrameRollsBackFailedWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "frames")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	payload := []byte("some payload")
	if err := appendFrame(f, payload); err != nil {
		t.Fatal(err)
	}
	// The header goes out, the payload does not.
	if err := appendFrame(&failingFile{File: f, n: 1}, payload); err == nil {
		t.Fatal("appendFrame succeeded despite a failed write")
	}
	if err := appendFrame(f, payload); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	r := bytes.NewReader(data)
	for i := range 2 {
		if got, err := readFrame(r); err != nil || !bytes.Equal(got, payload) {
			t.Errorf("frame %d: got %q, %v", i, got, err)
		}
	}
	if _, err := readFrame(r); err != io.EOF {
		t.Errorf("after the last frame: got %v, want io.EOF", err)
	}
}
