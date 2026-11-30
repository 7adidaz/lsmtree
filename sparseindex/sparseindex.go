package sparseindex

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"main/interfaces"
	"main/memtable"
	"main/record"
)

type BlockHandle struct {
	// Key is build-time only; not serialized.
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
	tree memtable.MemTableImplementation
}

func New() *SparseIndex {
	return &SparseIndex{tree: memtable.NewAVLTree()}
}

func (s *SparseIndex) Put(key interfaces.Comparable, h BlockHandle) {
	s.tree.Put(key, h.toBytes())
}

func (s *SparseIndex) Floor(key interfaces.Comparable) (BlockHandle, bool) {
	b := s.tree.Floor(key)
	if b == nil {
		return BlockHandle{}, false
	}
	return blockHandleFromBytes(b), true
}

func (s *SparseIndex) Len() int {
	return s.tree.Len()
}

func (s *SparseIndex) ToBytes() []byte {
	buf := new(bytes.Buffer)
	for _, kv := range s.tree.ToKVs() {
		_ = record.WriteEntry(buf, kv.Key, kv.Value)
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
		s.tree.Put(key, payload)
	}
}
