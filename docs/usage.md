# Using the engine from Go

How to open a store, read and write keys, and scan a range from Go code. The examples import `main/lsmtree` and `main/keys`.

## Open and close

```go
db, err := lsmtree.NewLSMTree("./data", 64<<10, 2, 0.01)
if err != nil {
 log.Fatal(err)
}
defer db.Close()
```

The arguments, in order:

| Argument | Meaning |
| --- | --- |
| `dataPath` | Directory for WAL and SSTable files. Created if missing. |
| `maxMemtableBytes` | Size at which the memtable is frozen and flushed to an SSTable. |
| `sparsityFactor` | An SSTable block holds this many entries. 1 indexes every key. |
| `falsePositiveRate` | Target for the bloom filters, between 0 and 1. |

Opening a directory that already holds data replays its WALs first, so every write that returned without an error is there again.

Nothing locks the data directory, so open it from one process at a time.

`Close` waits for pending flushes. Finish every `Get` and `Scan` before calling it, and make no calls after it.

## Keys

A key is a `keys.NewStringKey("user:42")` or a `keys.NewIntKey(42)`. String keys sort byte by byte, int keys numerically.

Use one key type per data directory. Comparing a string key with an int key panics.

## Put, Get, Delete

```go
k := keys.NewStringKey("user:42")

if err := db.Put(k, []byte("ada")); err != nil { ... }

value, found, err := db.Get(k)

if err := db.Delete(k); err != nil { ... }
```

- `Put` and `Delete` return after the write is fsynced to the WAL.
- `Get` returns `found == false` for a key that was never written or was deleted. That is not an error.
- Deleting a key that does not exist is fine.
- Treat the slice from `Get` as read-only.

## Scan

`Scan(lo, hi)` walks the keys in `[lo, hi)` in order. `lo` is included, `hi` is not. Pass `nil` for either side to leave it open.

```go
it := db.Scan(keys.NewStringKey("user:"), keys.NewStringKey("user;"))
defer it.Close()

for it.Next() {
 handle(it.Key(), it.Value())
}
if err := it.Err(); err != nil {
 log.Fatal(err)
}
```

- The example covers every key starting with `user:`, because `;` is the character right after `:`.
- Each key appears once, with its latest value. Deleted keys do not appear.
- `Next` returns false both at the end of the range and on an error, so check `Err` after the loop.
- A scan does not see writes made to the active memtable after `Scan` was called.
- Scans are not exposed over the REST API yet.

## Stats

`Stats()` returns a snapshot of the read counters since the store was opened. `Sub` gives the counters for the work between two snapshots.

```go
before := db.Stats()
runWorkload(db)
d := db.Stats().Sub(before)

fmt.Println(d.ReadAmp, d.WastedReads)
```

| Field | Meaning |
| --- | --- |
| `Gets` | Calls to `Get`. |
| `MemtableHits` | Gets answered from a memtable, with no disk read. |
| `TablesProbed` | SSTables consulted. |
| `BloomNegatives` | Probes the bloom filter ruled out. |
| `BlockReads`, `BlockBytes` | Data blocks read from disk, and their size. |
| `BlockHits` | Block reads that found the key. |
| `SSTables` | SSTables in the store right now. |
| `ReadAmp` | `BlockReads / Gets`. |
| `WastedReads` | `BlockReads - BlockHits`. |

- Scans are not counted, and the counters reset on restart.
- Over REST the same snapshot is at `GET /stats`, under `read`, as JSON with snake_case names.

## Concurrency

All methods can be called from several goroutines. Writes are applied one at a time; reads run alongside each other.

## Errors worth knowing

- A corrupt file is reported, never papered over: opening a store with a damaged SSTable fails, and a damaged block fails the `Get` or `Scan` that reads it.
- If a background flush keeps failing, the engine gives up on it after a few retries, and every later `Put` and `Delete` returns that error. Reads still work. Fix the cause (usually disk space or permissions) and reopen.
