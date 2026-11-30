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
//	[data]   sorted entries (see writeEntries)
//	[filter] bloom filter over every key
//	[index]  sparse index: every sampling-th key -> block start+size
//	[footer] filterLen uint32 | indexLen uint32 | version uint32
//
// The data section starts at offset 0, so index handles are file offsets.

// unknown versions are rejected.
const sstableFormatVersion uint32 = 1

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
	sparseIndex := sparseindex.New()
	entries := mt.ToKVs()
	bloomFilter := bloomfilter.NewBloomFilter(uint32(len(entries)), opts.falsePositiveRate)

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

	if err := writeSSTable(f, entries, bloomFilter, sparseIndex, opts.sparsityFactor); err != nil {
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

// writeSSTable writes a complete SSTable to w, section by section. Unlike
// writeEntries, the filter and index are required: every file carries them.
func writeSSTable(w io.Writer, entries []*memtable.Entry,
	bloomFilter *bloomfilter.BloomFilter,
	index *sparseindex.SparseIndex,
	sampling uint32) error {

	data, err := writeEntries(entries, bloomFilter, index, sampling)
	if err != nil {
		return err
	}
	if _, err := w.Write(data); err != nil {
		return err
	}

	filterBytes := bloomFilter.ToBytes()
	if _, err := w.Write(filterBytes); err != nil {
		return err
	}

	indexBytes := index.ToBytes()
	if _, err := w.Write(indexBytes); err != nil {
		return err
	}

	return writeFooter(w, len(filterBytes), len(indexBytes))
}

// writeEntries encodes the sorted entries as records, feeding bloomFilter
// and sampling block starts into index; either may be nil.
func writeEntries(entries []*memtable.Entry,
	bloomFilter *bloomfilter.BloomFilter,
	index *sparseindex.SparseIndex,
	sampling uint32) ([]byte, error) {

	buf := new(bytes.Buffer)
	var blocks []sparseindex.BlockHandle
	for i, entry := range entries {
		if bloomFilter != nil {
			bloomFilter.Insert(entry.Key)
		}
		if index != nil && sampling > 0 && uint32(i)%sampling == 0 {
			blocks = append(blocks, sparseindex.BlockHandle{Key: entry.Key, Start: buf.Len()})
		}

		if err := record.WriteEntry(buf, entry.Key, entry.Value); err != nil {
			return nil, err
		}
	}
	indexBlocks(index, blocks, buf.Len())
	return buf.Bytes(), nil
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
		return nil, err
	}

	indexStart := size - footerSize - indexLen
	filterStart := indexStart - filterLen
	if filterStart < 0 {
		return nil, errors.New("sstable: section lengths exceed file size")
	}

	filterBytes, err := readSection(f, filterStart, filterLen)
	if err != nil {
		return nil, err
	}
	bloomFilter, err := bloomfilter.FromBytes(filterBytes)
	if err != nil {
		return nil, err
	}

	indexBytes, err := readSection(f, indexStart, indexLen)
	if err != nil {
		return nil, err
	}
	sparseIndex, err := sparseindex.FromBytes(indexBytes)
	if err != nil {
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

func (t *SSTable) Close() error {
	return t.file.Close()
}

func readFooter(f *os.File, size int64) (filterLen, indexLen int64, err error) {
	if size < footerSize {
		return 0, 0, errors.New("sstable: file too small for footer")
	}

	footer := make([]byte, footerSize)
	if _, err := f.ReadAt(footer, size-footerSize); err != nil {
		return 0, 0, err
	}
	if v := binary.BigEndian.Uint32(footer[8:12]); v != sstableFormatVersion {
		return 0, 0, fmt.Errorf("sstable: unknown format version %d", v)
	}

	filterLen = int64(binary.BigEndian.Uint32(footer[0:4]))
	indexLen = int64(binary.BigEndian.Uint32(footer[4:8]))
	return filterLen, indexLen, nil
}

func readSection(f *os.File, start, length int64) ([]byte, error) {
	b := make([]byte, length)
	_, err := f.ReadAt(b, start)
	return b, err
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

	dataBuf, err := t.readBlock(handle)
	if err != nil {
		return nil, err
	}
	return findInBlock(dataBuf, key)
}

func (t *SSTable) readBlock(h sparseindex.BlockHandle) (*bytes.Reader, error) {
	buffer := make([]byte, h.Size)
	if _, err := t.file.ReadAt(buffer, int64(h.Start)); err != nil {
		return nil, err
	}

	return bytes.NewReader(buffer), nil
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
