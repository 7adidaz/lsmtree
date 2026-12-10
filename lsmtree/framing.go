package lsmtree

import (
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"os"
)

// CRC32C framing shared by WAL records and every SSTable section except
// the footer:
//
//	[4 bytes] - CRC32C of the payload
//	[4 bytes] - payload length
//	[N bytes] - payload

const frameHeaderSize = 8

var crcTable = crc32.MakeTable(crc32.Castagnoli)

var errCorruptFrame = errors.New("frame crc mismatch")

func writeFrame(w io.Writer, payload []byte) error {
	var header [frameHeaderSize]byte
	binary.BigEndian.PutUint32(header[0:4], crc32.Checksum(payload, crcTable))
	binary.BigEndian.PutUint32(header[4:8], uint32(len(payload)))
	if _, err := w.Write(header[:]); err != nil {
		return err
	}
	_, err := w.Write(payload)
	return err
}

type frameFile interface {
	io.Writer
	Stat() (os.FileInfo, error)
	Truncate(size int64) error
	Sync() error
}

// appendFrame rolls the file back on failure, so a retry never lands after a partial frame.
func appendFrame(f frameFile, payload []byte) error {
	info, err := f.Stat()
	if err != nil {
		return err
	}

	err = writeFrame(f, payload)
	if err == nil {
		err = f.Sync()
	}
	if err != nil {
		return errors.Join(err, f.Truncate(info.Size()))
	}
	return nil
}

func verifyFrame(frame []byte) ([]byte, error) {
	if len(frame) < frameHeaderSize {
		return nil, errCorruptFrame
	}
	want := binary.BigEndian.Uint32(frame[0:4])
	length := binary.BigEndian.Uint32(frame[4:8])
	if int64(length) != int64(len(frame))-frameHeaderSize {
		return nil, errCorruptFrame
	}
	payload := frame[frameHeaderSize:]
	if crc32.Checksum(payload, crcTable) != want {
		return nil, errCorruptFrame
	}
	return payload, nil
}

func readFrame(r io.Reader) ([]byte, error) {
	header := make([]byte, frameHeaderSize)
	if _, err := io.ReadFull(r, header); err != nil {
		return nil, err
	}
	want := binary.BigEndian.Uint32(header[0:4])
	length := binary.BigEndian.Uint32(header[4:8])

	payload := make([]byte, length)
	if _, err := io.ReadFull(r, payload); err != nil {
		if err == io.EOF { // header only: torn
			err = io.ErrUnexpectedEOF
		}
		return nil, err
	}
	if crc32.Checksum(payload, crcTable) != want {
		return nil, errCorruptFrame
	}
	return payload, nil
}

// size is the whole frame, header included.
func readFrameAt(r io.ReaderAt, start, size int64) ([]byte, error) {
	frame := make([]byte, size)
	if _, err := r.ReadAt(frame, start); err != nil {
		return nil, err
	}
	return verifyFrame(frame)
}
