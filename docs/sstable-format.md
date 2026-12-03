# SSTable file format

``` text
[data]    sorted entries, one frame per block
[filter]  bloom filter over every key in the table, one frame
[index]   sparse index: every sampling-th key -> block start+size, then
          max key -> end of data; one frame
[footer]  filterLen uint32 | indexLen uint32 | version uint32
```

Every frame is `crc32c uint32 | payload len uint32 | payload` (see
`lsmtree/framing.go`). The footer is the only unframed part; its lengths
count whole frames, header included, so a corrupt length makes the section
it points at fail verification.

## Write path

``` text
saveSSTable
 (1) create sstable_N.tmp
 (2) writeSSTable:
      (2a) writeBlocks ────────────▶ [data]   one CRC frame per block
            └ fills filter + index, seals the index with the max key
      (2b) filter.ToBytes ─────────▶ [filter] one CRC frame
      (2c) index.ToBytes ──────────▶ [index]  one CRC frame
      (2d) writeFooter ────────────▶ [footer]
 (3) fsync file
 (4) rename .tmp → sstable_N   ◀── commit point
 (5) fsync dir
```

## Read path

``` text
loadSSTable
 (1) open, stat
 (2) loadMetadata:
      (2a) read the footer FIRST: it locates the other sections
      (2b) compute section offsets (backwards from the footer)
      (2c) readFrameAt ─▶ bloomfilter.FromBytes ◀── [filter]
      (2d) readFrameAt ─▶ sparseindex.FromBytes ◀── [index]
     min key = the first index key (the smallest key is always sampled)
     max key = the index's end handle

per Get, lazily:
 Find ─▶ (1) bloom filter? sparse-index floor?
         (2) readFrameAt(handle) ─▶ block   one ReadAt of start+size, CRC check
         (3) findInBlock ─▶ payload         linear scan inside the block
```
