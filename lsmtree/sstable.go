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
//	[index]  sparse index: every sampling-th key -> block start+size, then
//	         max key -> end of data; one frame
//	[footer] filterLen uint32 | indexLen uint32 | version uint32
//
// Frames are CRC32C-checked (see framing.go); footer lengths include the
// frame header.
// The data section starts at offset 0, so index handles are file offsets.

const sstableFormatVersion uint32 = 3

const footerSize = 12

type sstableOptions struct {
	maxMemtableBytes  uint32
	sparsityFactor    uint32
	falsePositiveRate float64
}

type SSTable struct {
	id             uint64
	dataLocation   string
	file           *os.File
	sparseIndex    *sparseindex.SparseIndex
	bloomfilter    *bloomfilter.BloomFilter
	minKey, maxKey interfaces.Comparable
}

func newSSTable(id uint64, path string, f *os.File,
	filter *bloomfilter.BloomFilter,
	index *sparseindex.SparseIndex) *SSTable {

	return &SSTable{
		id:           id,
		dataLocation: path,
		file:         f,
		sparseIndex:  index,
		bloomfilter:  filter,
		minKey:       index.MinKey(),
		maxKey:       index.MaxKey(),
	}
}

func (t *SSTable) Close() error {
	return t.file.Close()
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
	return newSSTable(id, path, f, bloomFilter, sparseIndex), nil
}

func writeSSTable(w io.Writer, entries []*memtable.Entry, opts sstableOptions) (*bloomfilter.BloomFilter, *sparseindex.SparseIndex, error) {
	if len(entries) == 0 {
		return nil, nil, errors.New("sstable: no entries to write")
	}

	bloomFilter := bloomfilter.NewBloomFilter(uint32(len(entries)), opts.falsePositiveRate)
	index := sparseindex.New()

	data := writeBlocks(entries, bloomFilter, index, opts.sparsityFactor)
	if _, err := w.Write(data); err != nil {
		return nil, nil, err
	}

	writeMeta := func(payload []byte) (int, error) {
		return frameHeaderSize + len(payload), writeFrame(w, payload)
	}

	filterSize, err := writeMeta(bloomFilter.ToBytes())
	if err != nil {
		return nil, nil, err
	}
	indexSize, err := writeMeta(index.ToBytes())
	if err != nil {
		return nil, nil, err
	}
	if err := writeFooter(w, filterSize, indexSize); err != nil {
		return nil, nil, err
	}

	return bloomFilter, index, nil
}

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
	index.Seal(entries[len(entries)-1].Key, buf.Len())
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

func writeFooter(w io.Writer, filterSize, indexSize int) error {
	b := make([]byte, footerSize)
	binary.BigEndian.PutUint32(b[0:4], uint32(filterSize))
	binary.BigEndian.PutUint32(b[4:8], uint32(indexSize))
	binary.BigEndian.PutUint32(b[8:12], sstableFormatVersion)
	_, err := w.Write(b)
	return err
}

// ---- read path ----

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

	bloomFilter, sparseIndex, err := loadMetadata(f, info.Size())
	if err != nil {
		return nil, fmt.Errorf("sstable %s: %w", path, err)
	}

	ok = true
	return newSSTable(id, path, f, bloomFilter, sparseIndex), nil
}

// Corruption fails the load; a future repair tool will rebuild the filter and index.
func loadMetadata(f *os.File, size int64) (*bloomfilter.BloomFilter, *sparseindex.SparseIndex, error) {
	if size < footerSize {
		return nil, nil, errors.New("footer: file too small")
	}

	footer := make([]byte, footerSize)
	if _, err := f.ReadAt(footer, size-footerSize); err != nil {
		return nil, nil, fmt.Errorf("footer: %w", err)
	}
	if v := binary.BigEndian.Uint32(footer[8:12]); v != sstableFormatVersion {
		return nil, nil, fmt.Errorf("footer: unknown format version %d", v)
	}

	filterSize := int64(binary.BigEndian.Uint32(footer[0:4]))
	indexSize := int64(binary.BigEndian.Uint32(footer[4:8]))
	indexStart := size - footerSize - indexSize
	filterStart := indexStart - filterSize
	if filterStart < 0 {
		return nil, nil, errors.New("footer: lengths exceed file size")
	}

	filterBytes, err := readFrameAt(f, filterStart, filterSize)
	if err != nil {
		return nil, nil, fmt.Errorf("filter: %w", err)
	}
	bloomFilter, err := bloomfilter.FromBytes(filterBytes)
	if err != nil {
		return nil, nil, fmt.Errorf("filter: %w", err)
	}

	indexBytes, err := readFrameAt(f, indexStart, indexSize)
	if err != nil {
		return nil, nil, fmt.Errorf("index: %w", err)
	}
	sparseIndex, err := sparseindex.FromBytes(indexBytes)
	if err != nil {
		return nil, nil, fmt.Errorf("index: %w", err)
	}
	if sparseIndex.MaxKey() == nil {
		return nil, nil, errors.New("index: no max key")
	}

	return bloomFilter, sparseIndex, nil
}

// ---- lookup ----

// Find returns the stored payload, or nil if this table has nothing to say
// about the key and the caller should look in older tables. A tombstone is an
// answer, so it comes back as a payload; decoding it is LSM.Get's job.
func (t *SSTable) Find(key interfaces.Comparable, stats *readStats) ([]byte, error) {
	stats.tablesProbed.Add(1)
	if !t.bloomfilter.Contains(key) {
		stats.bloomNegatives.Add(1)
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

	stats.blockReads.Add(1)
	stats.blockBytes.Add(uint64(handle.Size))

	payload, err := findInBlock(bytes.NewReader(block), key)
	if payload != nil {
		stats.blockHits.Add(1)
	}
	return payload, err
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
