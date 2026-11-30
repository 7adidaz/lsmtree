package lsmtree

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"main/bloomfilter"
	"main/interfaces"
	"main/memtable"
	"main/record"
	"main/sparseindex"
)

// An SSTable file is laid out as:
//
//	[data]   sorted entries, one frame per block (see writeBlocks)
//	[filter] bloom filter over every key, one frame
//	[index]  sparse index: every sampling-th key -> block start+size, one frame
//	[footer] filterLen uint32 | indexLen uint32 | version uint32
//
// Frames are CRC32C-checked (see framing.go); footer lengths include the
// frame header.
// The data section starts at offset 0, so index handles are file offsets.

// unknown versions are rejected.
const sstableFormatVersion uint32 = 2

// footerSize is the footer's fixed length.
const footerSize = 12

type SSTable struct {
	id           uint64
	dataLocation string
	file         *os.File
	sparseIndex  *sparseindex.SparseIndex
	bloomfilter  *bloomfilter.BloomFilter
}

type sstableOptions struct {
	maxMemtableBytes  uint32
	sparsityFactor    uint32
	falsePositiveRate float64
}

// ---- write path ----
func saveSSTable(dataPath string, id uint64, mt *memtable.MemTable, opts sstableOptions) (*SSTable, error) {
	tmpPath := filepath.Join(dataPath, fileName(sstablePrefix, id, ".tmp"))
	f, err := os.Create(tmpPath)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			f.Close()
		}
	}()

	bloomFilter, sparseIndex, err := writeSSTable(f, mt.ToKVs(), opts)
	if err != nil {
		return nil, err
	}

	if err := f.Sync(); err != nil {
		return nil, err
	}

	// commit point: the SSTable appears completely or not at all.
	path := filepath.Join(dataPath, fileName(sstablePrefix, id, ""))
	if err := os.Rename(tmpPath, path); err != nil {
		return nil, err
	}
	if err := syncDir(dataPath); err != nil {
		return nil, err
	}

	ok = true
	return &SSTable{
		id:           id,
		dataLocation: path,
		file:         f,
		sparseIndex:  sparseIndex,
		bloomfilter:  bloomFilter,
	}, nil
}

// writeSSTable returns the bloom filter and sparse index it built.
func writeSSTable(w io.Writer, entries []*memtable.Entry, opts sstableOptions) (*bloomfilter.BloomFilter, *sparseindex.SparseIndex, error) {
	bloomFilter := bloomfilter.NewBloomFilter(uint32(len(entries)), opts.falsePositiveRate)
	index := sparseindex.New()

	data := writeBlocks(entries, bloomFilter, index, opts.sparsityFactor)
	if _, err := w.Write(data); err != nil {
		return nil, nil, err
	}

	filterBytes := bloomFilter.ToBytes()
	if err := writeFrame(w, filterBytes); err != nil {
		return nil, nil, err
	}

	indexBytes := index.ToBytes()
	if err := writeFrame(w, indexBytes); err != nil {
		return nil, nil, err
	}

	filterLen := frameHeaderSize + len(filterBytes)
	indexLen := frameHeaderSize + len(indexBytes)
	if err := writeFooter(w, filterLen, indexLen); err != nil {
		return nil, nil, err
	}
	return bloomFilter, index, nil
}

// writeBlocks frames sampling entries per block and fills bloomFilter and index.
func writeBlocks(entries []*memtable.Entry,
	bloomFilter *bloomfilter.BloomFilter,
	index *sparseindex.SparseIndex,
	sampling uint32) []byte {

	buf := new(bytes.Buffer)
	block := new(bytes.Buffer)

	flushBlock := func() {
		_ = writeFrame(buf, block.Bytes())
		block.Reset()
	}

	var blocks []sparseindex.BlockHandle
	for i, entry := range entries {
		bloomFilter.Insert(entry.Key)

		if uint32(i)%sampling == 0 {
			if i > 0 {
				flushBlock()
			}
			blocks = append(blocks, sparseindex.BlockHandle{Key: entry.Key, Start: buf.Len()})
		}

		_ = record.WriteEntry(block, entry.Key, entry.Value)
	}

	if block.Len() > 0 {
		flushBlock()
	}

	indexBlocks(index, blocks, buf.Len())
	return buf.Bytes()
}

// indexBlocks fills in each block's length (known once the next block starts)
// and puts the finished handles into the index.
func indexBlocks(index *sparseindex.SparseIndex, blocks []sparseindex.BlockHandle, total int) {
	for i := range blocks {
		end := total
		if i+1 < len(blocks) {
			end = blocks[i+1].Start
		}
		blocks[i].Size = end - blocks[i].Start
		index.Put(blocks[i].Key, blocks[i])
	}
}

func writeFooter(w io.Writer, filterLen, indexLen int) error {
	footer := make([]byte, footerSize)
	binary.BigEndian.PutUint32(footer[0:4], uint32(filterLen))
	binary.BigEndian.PutUint32(footer[4:8], uint32(indexLen))
	binary.BigEndian.PutUint32(footer[8:12], sstableFormatVersion)
	_, err := w.Write(footer)
	return err
}

// ---- read path ----

// loadSSTable reads the footer and rebuilds the bloom filter and sparse
// index from their sections; the data section is only read on Find.
func loadSSTable(path string, id uint64) (*SSTable, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			f.Close()
		}
	}()

	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	size := info.Size()

	filterLen, indexLen, err := readFooter(f, size)
	if err != nil {
		return nil, fmt.Errorf("sstable %s: footer: %w", path, err)
	}

	indexStart := size - footerSize - indexLen
	filterStart := indexStart - filterLen
	if filterStart < 0 {
		return nil, fmt.Errorf("sstable %s: footer: section lengths exceed file size", path)
	}

	// Corruption fails the load; a future repair tool will rebuild both.
	bloomFilter, err := loadFilter(f, filterStart, filterLen)
	if err != nil {
		return nil, fmt.Errorf("sstable %s: filter: %w", path, err)
	}

	sparseIndex, err := loadIndex(f, indexStart, indexLen)
	if err != nil {
		return nil, fmt.Errorf("sstable %s: index: %w", path, err)
	}

	ok = true
	return &SSTable{
		id:           id,
		dataLocation: path,
		file:         f,
		sparseIndex:  sparseIndex,
		bloomfilter:  bloomFilter,
	}, nil
}

func readFooter(f *os.File, size int64) (filterLen, indexLen int64, err error) {
	if size < footerSize {
		return 0, 0, errors.New("file too small for footer")
	}

	footer := make([]byte, footerSize)
	if _, err := f.ReadAt(footer, size-footerSize); err != nil {
		return 0, 0, err
	}
	if v := binary.BigEndian.Uint32(footer[8:12]); v != sstableFormatVersion {
		return 0, 0, fmt.Errorf("unknown format version %d", v)
	}

	filterLen = int64(binary.BigEndian.Uint32(footer[0:4]))
	indexLen = int64(binary.BigEndian.Uint32(footer[4:8]))
	return filterLen, indexLen, nil
}

func loadFilter(f *os.File, start, length int64) (*bloomfilter.BloomFilter, error) {
	b, err := readFrameAt(f, start, length)
	if err != nil {
		return nil, err
	}
	return bloomfilter.FromBytes(b)
}

func loadIndex(f *os.File, start, length int64) (*sparseindex.SparseIndex, error) {
	b, err := readFrameAt(f, start, length)
	if err != nil {
		return nil, err
	}
	return sparseindex.FromBytes(b)
}

func (t *SSTable) Close() error {
	return t.file.Close()
}

// Find returns the stored payload, or nil if this table has nothing to say
// about the key and the caller should look in older tables. A tombstone is an
// answer, so it comes back as a payload; decoding it is LSM.Get's job.
func (t *SSTable) Find(key interfaces.Comparable) ([]byte, error) {
	if !t.bloomfilter.Contains(key) {
		return nil, nil
	}

	// the smallest key in the table is always sampled, so a missing floor means
	// the key sorts before every key in this SSTable.
	handle, ok := t.sparseIndex.Floor(key)
	if !ok {
		return nil, nil
	}

	block, err := readFrameAt(t.file, int64(handle.Start), int64(handle.Size))
	if err != nil {
		return nil, fmt.Errorf("sstable %s: block at %d: %w", t.dataLocation, handle.Start, err)
	}
	return findInBlock(bytes.NewReader(block), key)
}

func findInBlock(r *bytes.Reader, key interfaces.Comparable) ([]byte, error) {
	for {
		parsedKey, payload, err := record.ReadEntry(r)
		if errors.Is(err, io.EOF) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}

		switch key.Compare(parsedKey) {
		case 0:
			return payload, nil
		case -1: // entries are sorted, so we've passed where key would be
			return nil, nil
		}
	}
}
