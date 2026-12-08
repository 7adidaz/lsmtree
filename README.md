# LSM Tree Key-Value Store

A Log-Structured Merge Tree (LSM Tree) key-value store written from scratch in Go, exposed over a small REST API.

- **Write:** through an fsync'd write-ahead log into an in-memory memtable; frozen memtables flush to immutable SSTables in the background
- **Read:** memtables first, then SSTables newest-to-oldest, using sparse indexes and bloom filters to skip disk work
- **Recovery:** WALs are replayed on startup, so no acknowledged write is lost

![Architecture: writes sort in memory and flush to disk in batches](assets/architecture.svg)

## Run & Test

```sh
go run main.go   # serves on :8080  

curl -X PUT localhost:8080/foo -d "bar"
curl localhost:8080/foo
curl -X DELETE localhost:8080/foo
curl localhost:8080/stats   # read counters and read amplification
```

To use the engine directly from Go (including range scans), see [docs/usage.md](docs/usage.md).

## AI Policy

- **Engine code:** written by hand.
- **Tests:** written and maintained by Claude, which owns the test suite.
- **Review and correctness:** done with Claude, since the project has no other contributor or peer reviewer.
- **Simulations scripts:** written and run by Claude, including the baseline below.

## Read amplification baseline

How reads degrade when nothing merges the SSTables: 100 simulated days of a write-heavy workload (60% puts, 8% deletes, 28% gets, 4% scans; 130,238 operations), with every answer checked against an in-memory model.

![SSTables on disk and read amplification over 100 simulated days](assets/read-amplification.svg)

| Measure | First 10 days | Last 10 days | Ideal |
| --- | --- | --- | --- |
| Block reads per get that reaches disk | 0.95 | 2.35 | 1 |
| Share of block reads that find nothing | 9% | 63% | 0% |

- **SSTables:** 554 by day 100, about 5.5 new per day.
- **Read amplification:** 0.41 block reads per get on day 1, 1.98 on day 100. It stays below 1 early because about one get in five is answered from a memtable.
- **Cause:** each SSTable's bloom filter is occasionally wrong, and the wrong answers add up as tables pile up. Compaction is what flattens both lines.

The counters behind these numbers are described in [docs/usage.md](docs/usage.md#stats).

## Roadmap

This roadmap comes out of a source-level study of production LSM engines (goleveldb, Pebble, Badger, Cassandra, ScyllaDB), comparing how each one solves the same problems and adapting the ideas that fit a small educational engine. Most items follow the LevelDB lineage as realized in Pebble.

Ordered by dependency: earlier items unblock later ones.

1. **Foundations**
   - [x] Byte-based memtable threshold (count bytes, not entries)
   - **Skiplist memtable** (replaces the AVL tree)
     - [x] Single-threaded skiplist behind `MemTableImplementation` (Pugh's insert, p=1/4)
     - [ ] Arena-backed nodes (one allocation, exact accounting)
     - concurrent access lives in §6, not here
   - **CRC checksums** (CRC32C, verify on read)
     - [x] WAL records
     - [x] SSTable data blocks, filter and index
2. **SSTable format** ([file layout](docs/sstable-format.md))
   - [x] Serialize the bloom filter and sparse index (`ToBytes`/`FromBytes`)
   - [x] Footer pointing at filter + index blocks; open reads footer instead of scanning
   - [x] Keep SSTables open (persistent reader per table)
3. **Read path**
   - [x] Iterator stack: per-block → per-table → merging iterator
   - [x] Hot-metadata caching (index and filter stay pinned in memory per open table)
   - [x] Measure read amplification
4. **Maintenance**
   - [ ] Minimal manifest (atomic install/remove of files)
   - [ ] Compaction, then a 2-level shape
   - [ ] Measure write/space amplification
   - [ ] Crash-injection tests
   - [ ] Block cache for data blocks (optional: only if measurements show block loads dominating)
5. **MVCC**
   - [ ] Sequence numbers in the internal key (overwrite becomes insert, drops `oldValueLen` in the memtable)
   - [ ] Atomic batches as the WAL unit
   - [ ] Snapshots + snapshot-pinned scans
6. **Concurrency** (one package, starts after §5)
   - [ ] Group commit: writer queue with a leader, fsync out from under the mutex
   - [ ] Lock-free memtable readers (single writer, atomic pointer publication)
   - [ ] Concurrent memtable writers (CAS skiplist + published-seqnum watermark)
