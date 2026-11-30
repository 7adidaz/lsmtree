package lsmtree

import (
	"bytes"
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
