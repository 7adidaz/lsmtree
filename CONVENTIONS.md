# Project conventions

## Returns

- Comma-ok with the value first: `(value, ok)`, `(value, ok, error)`, like
  map lookups. Applies to `Get`, `Floor`, `LSM.Get`.

## Serialization

- Integers are big-endian on disk.
- On-disk payloads that must survive crashes are CRC32C-framed; the frame
  format lives in `lsmtree/framing.go`.
- A component that lives in a file owns its encoding: `ToBytes() []byte`
  method, package-level `FromBytes(data []byte) (*T, error)`.
- `FromBytes` reads untrusted bytes: validate lengths and invariants, return
  an error, never panic. Every pair gets a round-trip test and a
  corrupt-input test in its own package.

## Verbs

- `save`/`load`: durable file operations (create, fsync, rename / open,
  locate, parse).
- `write`/`read`: bytes through an `io.Writer`, into a returned buffer, or
  at file offsets.
- `ToBytes`/`FromBytes`: memory <-> bytes, no I/O.
- `verify`: integrity check of bytes already in memory, no copying.

## Size vs Len

- `Size()` returns **bytes**. For the memtable this is the sum of encoded key
  bytes (`key.Size()`, the `ToBytes` length) and value bytes. Byte sizes drive
  flush decisions.
- `Len()` returns the **number of entries**, like Go's built-in `len`.
- Parameters and fields measured in bytes carry the unit in their name, e.g.
  `maxMemtableBytes`.
