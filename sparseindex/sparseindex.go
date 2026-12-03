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
// A sealed index ends with one extra handle that is not a block: the table's
// max key, pointing at the end of the data with Size 0.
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

// No Put may follow.
func (s *SparseIndex) Seal(maxKey interfaces.Comparable, dataEnd int) {
	s.Put(maxKey, BlockHandle{Start: dataEnd})
}

func (s *SparseIndex) sealed() bool {
	n := len(s.handles)
	return n > 0 && s.handles[n-1].Size == 0
}

func (s *SparseIndex) blocks() []BlockHandle {
	if s.sealed() {
		return s.handles[:len(s.handles)-1]
	}
	return s.handles
}

func (s *SparseIndex) MinKey() interfaces.Comparable {
	blocks := s.blocks()
	if len(blocks) == 0 {
		return nil
	}
	return blocks[0].Key
}

// MaxKey returns nil until the index is sealed.
func (s *SparseIndex) MaxKey() interfaces.Comparable {
	if !s.sealed() {
		return nil
	}
	return s.handles[len(s.handles)-1].Key
}

// FloorIndex returns -1 if key sorts before every block.
func (s *SparseIndex) FloorIndex(key interfaces.Comparable) int {
	blocks := s.blocks()
	return sort.Search(len(blocks), func(i int) bool {
		return blocks[i].Key.Compare(key) > 0
	}) - 1
}

func (s *SparseIndex) Floor(key interfaces.Comparable) (BlockHandle, bool) {
	i := s.FloorIndex(key)
	if i < 0 {
		return BlockHandle{}, false
	}
	return s.handles[i], true
}

// Handles returns the blocks only; callers must not modify the slice.
func (s *SparseIndex) Handles() []BlockHandle {
	return s.blocks()
}

// Len counts blocks.
func (s *SparseIndex) Len() int {
	return len(s.blocks())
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
		if s.sealed() {
			return nil, errors.New("sparseindex: handle after the end handle")
		}

		h := blockHandleFromBytes(payload)
		isEnd := h.Size == 0
		n := len(s.handles)
		if n == 0 && isEnd {
			return nil, errors.New("sparseindex: end handle without blocks")
		}

		// FloorIndex binary-searches, so keys must be one type and ascending.
		// The end handle may repeat the last block's key (a one-entry block).
		if n > 0 {
			prev := s.handles[n-1].Key
			if reflect.TypeOf(prev) != reflect.TypeOf(key) {
				return nil, errors.New("sparseindex: mixed key types")
			}
			if c := prev.Compare(key); c > 0 || (c == 0 && !isEnd) {
				return nil, errors.New("sparseindex: keys are not ascending")
			}
		}
		s.Put(key, h)
	}
}
