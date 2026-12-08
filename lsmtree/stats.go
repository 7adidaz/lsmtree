package lsmtree

import "sync/atomic"

type readStats struct {
	gets           atomic.Uint64
	memtableHits   atomic.Uint64
	tablesProbed   atomic.Uint64
	bloomNegatives atomic.Uint64
	blockReads     atomic.Uint64
	blockBytes     atomic.Uint64
	blockHits      atomic.Uint64
}

type Stats struct {
	Gets           uint64 `json:"gets"`
	MemtableHits   uint64 `json:"memtable_hits"`
	TablesProbed   uint64 `json:"tables_probed"`
	BloomNegatives uint64 `json:"bloom_negatives"`
	BlockReads     uint64 `json:"block_reads"`
	BlockBytes     uint64 `json:"block_bytes"`
	BlockHits      uint64 `json:"block_hits"`

	SSTables int `json:"sstables"`

	// derived from the counters above, see derive
	ReadAmp     float64 `json:"read_amp"`
	WastedReads uint64  `json:"wasted_reads"`
}

func (l *LSM) Stats() Stats {
	l.mu.RLock()
	sstables := len(l.sstables)
	l.mu.RUnlock()

	return Stats{
		Gets:           l.stats.gets.Load(),
		MemtableHits:   l.stats.memtableHits.Load(),
		TablesProbed:   l.stats.tablesProbed.Load(),
		BloomNegatives: l.stats.bloomNegatives.Load(),
		BlockReads:     l.stats.blockReads.Load(),
		BlockBytes:     l.stats.blockBytes.Load(),
		BlockHits:      l.stats.blockHits.Load(),
		SSTables:       sstables,
	}.derive()
}

// derive fills the computed fields; every Stats handed out goes through it.
func (s Stats) derive() Stats {
	s.ReadAmp = 0
	if s.Gets > 0 {
		s.ReadAmp = float64(s.BlockReads) / float64(s.Gets)
	}
	s.WastedReads = s.BlockReads - s.BlockHits
	return s
}

func (s Stats) Sub(prev Stats) Stats {
	return Stats{
		Gets:           s.Gets - prev.Gets,
		MemtableHits:   s.MemtableHits - prev.MemtableHits,
		TablesProbed:   s.TablesProbed - prev.TablesProbed,
		BloomNegatives: s.BloomNegatives - prev.BloomNegatives,
		BlockReads:     s.BlockReads - prev.BlockReads,
		BlockBytes:     s.BlockBytes - prev.BlockBytes,
		BlockHits:      s.BlockHits - prev.BlockHits,
		SSTables:       s.SSTables,
	}.derive()
}
