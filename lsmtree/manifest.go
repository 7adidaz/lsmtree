package lsmtree

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
)

const manifestName = "MANIFEST"

type manifestOp uint8

const (
	manifestAdd    manifestOp = 0x00
	manifestRemove manifestOp = 0x01
)

// Encoded as [1 byte op][8 bytes id][1 byte level].
type manifestChange struct {
	op    manifestOp
	id    uint64
	level uint8
}

const manifestChangeSize = 10

type Manifest struct {
	dataLocation string
	file         *os.File
}

func openManifest(path string) (*Manifest, error) {
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return nil, err
	}
	return &Manifest{dataLocation: path, file: file}, nil
}

func (m *Manifest) Append(changes []manifestChange) error {
	if len(changes) == 0 {
		return errors.New("manifest: empty change set")
	}

	buf := make([]byte, 0, len(changes)*manifestChangeSize)
	for _, c := range changes {
		buf = append(buf, byte(c.op))
		buf = binary.BigEndian.AppendUint64(buf, c.id)
		buf = append(buf, c.level)
	}
	return appendFrame(m.file, buf)
}

func (m *Manifest) Close() error {
	return m.file.Close()
}

func (m *Manifest) Replay() (map[uint64]uint8, error) {
	file, err := os.Open(m.dataLocation)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	live := make(map[uint64]uint8)
	r := &countingReader{r: bufio.NewReader(file)}
	for {
		good := r.n
		payload, err := readFrame(r)
		if errors.Is(err, io.EOF) {
			return live, nil
		}
		if errors.Is(err, io.ErrUnexpectedEOF) {
			return live, os.Truncate(m.dataLocation, good)
		}
		if err != nil {
			return nil, fmt.Errorf("manifest %s: record at %d: %w", m.dataLocation, good, err)
		}

		// Append never writes an empty set; a zeroed header passes the CRC.
		if len(payload) == 0 || len(payload)%manifestChangeSize != 0 {
			return nil, fmt.Errorf("manifest %s: record at %d: %w", m.dataLocation, good, errCorruptFrame)
		}

		for ; len(payload) > 0; payload = payload[manifestChangeSize:] {
			id := binary.BigEndian.Uint64(payload[1:9])
			switch manifestOp(payload[0]) {
			case manifestAdd:
				live[id] = payload[9]
			case manifestRemove:
				delete(live, id)
			default:
				return nil, fmt.Errorf("manifest %s: record at %d: unknown op 0x%02x", m.dataLocation, good, payload[0])
			}
		}
	}
}
