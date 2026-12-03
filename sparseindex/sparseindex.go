package sparseindex

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"reflect"
	"sort"

	"main/interfaces"
	"main/record"
)

type BlockHandle struct {
	Key   interfaces.Comparable
	Start int
	Size  int
}

func (h *BlockHandle) toBytes() []byte {
	b := make([]byte, 8)
	binary.BigEndian.PutUint32(b[0:4], uint32(h.Start))
	binary.BigEndian.PutUint32(b[4:8], uint32(h.Size))
	return b
}

func blockHandleFromBytes(b []byte) BlockHandle {
	return BlockHandle{
		Start: int(binary.BigEndian.Uint32(b[0:4])),
		Size:  int(binary.BigEndian.Uint32(b[4:8])),
	}
}

// SparseIndex maps each sampled key to the handle of the block it starts.
type SparseIndex struct {
	handles []BlockHandle
}

func New() *SparseIndex {
	return &SparseIndex{}
}

// Keys must arrive in ascending order.
func (s *SparseIndex) Put(key interfaces.Comparable, h BlockHandle) {
	h.Key = key
	s.handles = append(s.handles, h)
}

// FloorIndex returns -1 if key sorts before every handle.
func (s *SparseIndex) FloorIndex(key interfaces.Comparable) int {
	return sort.Search(len(s.handles), func(i int) bool {
		return s.handles[i].Key.Compare(key) > 0
	}) - 1
}

func (s *SparseIndex) Floor(key interfaces.Comparable) (BlockHandle, bool) {
	i := s.FloorIndex(key)
	if i < 0 {
		return BlockHandle{}, false
	}
	return s.handles[i], true
}

// Callers must not modify the returned slice.
func (s *SparseIndex) Handles() []BlockHandle {
	return s.handles
}

func (s *SparseIndex) Len() int {
	return len(s.handles)
}

func (s *SparseIndex) ToBytes() []byte {
	buf := new(bytes.Buffer)
	for _, h := range s.handles {
		_ = record.WriteEntry(buf, h.Key, h.toBytes())
	}
	return buf.Bytes()
}

func FromBytes(data []byte) (*SparseIndex, error) {
	s := New()
	r := bytes.NewReader(data)
	for {
		key, payload, err := record.ReadEntry(r)
		if errors.Is(err, io.EOF) {
			return s, nil
		}
		if err != nil {
			return nil, err
		}
		if len(payload) != 8 {
			return nil, fmt.Errorf("sparseindex: handle is %d bytes, want 8", len(payload))
		}

		// FloorIndex binary-searches, so keys must be one type and ascending.
		if n := len(s.handles); n > 0 {
			prev := s.handles[n-1].Key
			if reflect.TypeOf(prev) != reflect.TypeOf(key) {
				return nil, errors.New("sparseindex: mixed key types")
			}
			if prev.Compare(key) >= 0 {
				return nil, errors.New("sparseindex: keys are not strictly ascending")
			}
		}
		s.Put(key, blockHandleFromBytes(payload))
	}
}
