package lsmtree

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"main/interfaces"
	"main/memtable"
	"main/record"
)

const walPrefix = "WAL_"

type WriteAheadLog struct {
	dataLocation string
	file         *os.File
}

func openWAL(path string) (*WriteAheadLog, error) {
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return nil, err
	}
	return &WriteAheadLog{dataLocation: path, file: file}, nil
}

func (w *WriteAheadLog) Append(key interfaces.Comparable, val []byte) error {
	buf := new(bytes.Buffer)
	_ = record.WriteEntry(buf, key, val)
	if err := writeFrame(w.file, buf.Bytes()); err != nil {
		return err
	}

	return w.file.Sync()
}

func (w *WriteAheadLog) Close() error {
	return w.file.Close()
}

// Remove is safe to retry.
func (w *WriteAheadLog) Remove() error {
	if err := w.file.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
		return err
	}
	if err := os.Remove(w.dataLocation); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return syncDir(filepath.Dir(w.dataLocation))
}

// Replay puts every record back into mt, oldest first. A torn tail is
// truncated; a checksum mismatch stops the replay.
func (w *WriteAheadLog) Replay(mt *memtable.MemTable) error {
	file, err := os.Open(w.dataLocation)
	if err != nil {
		return err
	}
	defer file.Close()

	r := &countingReader{r: bufio.NewReader(file)}
	for {
		good := r.n
		payload, err := readFrame(r)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if errors.Is(err, io.ErrUnexpectedEOF) {
			return os.Truncate(w.dataLocation, good)
		}
		if err != nil {
			return fmt.Errorf("wal %s: record at %d: %w", w.dataLocation, good, err)
		}

		// Append never writes an empty record; a zeroed header passes the CRC.
		if len(payload) == 0 {
			return fmt.Errorf("wal %s: record at %d: %w", w.dataLocation, good, errCorruptFrame)
		}

		key, val, err := record.ReadEntry(bytes.NewReader(payload))
		if err != nil {
			return fmt.Errorf("wal %s: record at %d: %w", w.dataLocation, good, err)
		}
		mt.Put(key, val)
	}
}
