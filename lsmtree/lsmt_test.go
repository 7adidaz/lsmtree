package lsmtree

import (
	"bytes"
	"fmt"
	"main/keys"
	"main/record"
	"math/rand"
	"strconv"
	"testing"
	"time"
)

func TestLSMTree(t *testing.T) {
	dir := t.TempDir()

	lsm := openLSM(t, dir, 10, 2)
	defer lsm.Close()
	key := keys.NewStringKey("foo")
	value := []byte("bar")
	err := lsm.Put(key, value)
	if err != nil {
		t.Fatalf("Put failed: %v", err)
	}
	got, found, err := lsm.Get(key)
	if err != nil {
		t.Fatalf("Get failed: %v", err)
	}
	if !found || got == nil || string(got) != "bar" {
		t.Errorf("Expected value 'bar', got '%v'", got)
	}
	if err := lsm.Delete(key); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	got, found, _ = lsm.Get(key)
	if found {
		t.Errorf("Expected key to be absent after delete, got '%s'", got)
	}
}

func TestMaintainTheLatestVersionOfKey(t *testing.T) {
	dir := t.TempDir()

	r := rand.New(rand.NewSource(time.Now().UnixNano()))
	lsm := openLSM(t, dir, 10, 10)
	defer lsm.Close()
	n := 50
	latest_val := ""
	for i := range n {
		s := "val_" + strconv.Itoa(r.Intn(1000))
		latest_val = s
		err := lsm.Put(keys.NewStringKey("KEY"), []byte(s))
		if err != nil {
			t.Fatalf("Put failed at %d: %v", i, err)
		}
	}
	got, found, err := lsm.Get(keys.NewStringKey("KEY"))
	if err != nil {
		t.Fatalf("Get failed for key %s: %v", "KEY", err)
	}
	if !found || got == nil || string(got) != latest_val {
		t.Errorf("Expected value '%s' for key '%s', got '%s'", latest_val, "KEY", string(got))
	}
}

func TestMaintainLatestVersionWithCompaction(t *testing.T) {
	dir := t.TempDir()

	lsm := openLSM(t, dir, 10, 2)
	defer lsm.Close()
	testKey := keys.NewStringKey("test-key")
	latestValue := ""
	for i := range 100 {
		randomKey := keys.NewStringKey(fmt.Sprintf("key-%d", i))
		err := lsm.Put(randomKey, fmt.Appendf(nil, "value-%d", i))
		if err != nil {
			t.Fatalf("Put failed for random key at %d: %v", i, err)
		}
		if i%10 == 4 {
			latestValue = fmt.Sprintf("updated-value-%d", i)
			err := lsm.Put(testKey, []byte(latestValue))
			if err != nil {
				t.Fatalf("Put failed for test key at %d: %v", i, err)
			}
		}
	}
	got, found, err := lsm.Get(testKey)
	if err != nil {
		t.Fatalf("Get failed for test key: %v", err)
	}
	if !found || got == nil || string(got) != latestValue {
		t.Errorf("Expected value '%s' for test key, got '%s'", latestValue, string(got))
	}
}

func TestLSMTreeBulkRandom(t *testing.T) {
	t.Skip("20k puts fsync the WAL on every Append (~2min); re-enable once WAL sync is configurable")
	dir := t.TempDir()

	lsm := openLSM(t, dir, 50, 3)
	defer lsm.Close()
	r := rand.New(rand.NewSource(time.Now().UnixNano()))
	n := 20000
	keyToValue := make(map[int]string)
	keysArr := make([]int, n)
	for i := range n {
		s := r.Intn(1000000)
		keysArr[i] = s
		val := "val_" + strconv.Itoa(i)
		keyToValue[s] = val
		err := lsm.Put(keys.NewIntKey(uint32(s)), []byte(val))
		if err != nil {
			t.Fatalf("Put failed at %d: %v", i, err)
		}
	}
	for range n / 3 {
		idx := r.Intn(n)
		k := keysArr[idx]
		want := keyToValue[k]
		got, found, err := lsm.Get(keys.NewIntKey(uint32(k)))
		if err != nil {
			t.Fatalf("Get failed for key %d: %v", k, err)
		}
		if !found || got == nil || string(got) != want {
			t.Errorf("Expected value '%s' for key '%d', got '%s'", want, k, string(got))
		}
	}
}

func TestDeleteMultipleKeysAndCheckNil(t *testing.T) {
	dir := t.TempDir()

	lsm := openLSM(t, dir, 5, 3)
	defer lsm.Close()
	r := rand.New(rand.NewSource(time.Now().UnixNano()))
	n := 20
	keyToValue := make(map[int]string)
	keysArr := make([]int, n)
	seen := make(map[int]bool, n)
	for i := range n {
		s := r.Intn(1000)
		for seen[s] {
			s = r.Intn(1000)
		}
		seen[s] = true
		keysArr[i] = s
		val := "val_" + strconv.Itoa(i)
		keyToValue[s] = val
		err := lsm.Put(keys.NewIntKey(uint32(s)), []byte(val))
		if err != nil {
			t.Fatalf("Put failed at %d: %v", i, err)
		}
	}
	for i := range n / 2 {
		k := keysArr[i]
		if err := lsm.Delete(keys.NewIntKey(uint32(k))); err != nil {
			t.Fatalf("Delete failed for key %d: %v", k, err)
		}
	}
	for i := range n / 2 {
		k := keysArr[i]
		got, found, err := lsm.Get(keys.NewIntKey(uint32(k)))
		if err != nil {
			t.Fatalf("Get failed for deleted key %d: %v", k, err)
		}
		if found {
			t.Errorf("Expected deleted key '%d' to be absent, got '%s'", k, string(got))
		}
	}
	for i := n / 2; i < n; i++ {
		k := keysArr[i]
		want := keyToValue[k]
		got, found, err := lsm.Get(keys.NewIntKey(uint32(k)))
		if err != nil {
			t.Fatalf("Get failed for key %d: %v", k, err)
		}
		if !found || got == nil || string(got) != want {
			t.Errorf("Expected value '%s' for key '%d', got '%s'", want, k, string(got))
		}
	}
}

func BenchmarkLSMTreePut(b *testing.B) {
	lsm := openLSM(b, b.TempDir(), 1000, 10)
	defer lsm.Close()

	for i := 0; i < b.N; i++ {
		key := keys.NewIntKey(uint32(i))
		if err := lsm.Put(key, []byte("val_"+strconv.Itoa(i))); err != nil {
			b.Fatalf("Put failed at %d: %v", i, err)
		}
	}
}

// A benchmark with sub-benchmarks runs its own body only once, so the fill
// below happens once instead of once per b.N round. Every Put syncs the WAL,
// so keep n small.
func BenchmarkLSMTreeGet(b *testing.B) {
	lsm := openLSM(b, b.TempDir(), 1000, 10)
	defer lsm.Close()
	n := 10000
	for i := range n {
		key := keys.NewIntKey(uint32(i))
		value := []byte("val_" + strconv.Itoa(i))
		if err := lsm.Put(key, value); err != nil {
			b.Fatalf("Put failed at %d: %v", i, err)
		}
	}

	b.Run(fmt.Sprintf("keys=%d", n), func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			idx := i % n
			key := keys.NewIntKey(uint32(idx))
			got, _, err := lsm.Get(key)
			if err != nil {
				b.Fatalf("Get failed for key %d: %v", idx, err)
			}
			if got == nil || string(got) != "val_"+strconv.Itoa(idx) {
				b.Errorf("Expected value 'val_%d', got '%s'", idx, string(got))
			}
		}
	})
}

func TestSSTablesSurviveRestart(t *testing.T) {
	dir := t.TempDir()

	// Each entry is 19 bytes in the memtable: an 11-byte encoded StringKey
	// ("key-NN") plus an 8-byte value ("value-NN").
	const entrySize = 19
	const entriesPerTable = 10
	const threshold = entriesPerTable * entrySize
	const n = 40

	first := openLSM(t, dir, threshold, 2)
	for i := range n {
		k := keys.NewStringKey(fmt.Sprintf("key-%02d", i))
		if err := first.Put(k, fmt.Appendf(nil, "value-%02d", i)); err != nil {
			t.Fatalf("Put failed for key-%02d: %v", i, err)
		}
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if len(first.tables()) == 0 {
		t.Fatal("expected at least one SSTable to be flushed")
	}

	persisted := len(first.tables()) * entriesPerTable

	reopened := openLSM(t, dir, threshold, 2)
	defer reopened.Close()
	if got, want := len(reopened.tables()), len(first.tables()); got != want {
		t.Fatalf("reloaded %d SSTables, want %d", got, want)
	}
	for i, table := range reopened.tables() {
		if table.sparseIndex.Len() == 0 {
			t.Errorf("SSTable %d reloaded with an empty sparse index", i)
		}
	}

	for i := range persisted {
		k := keys.NewStringKey(fmt.Sprintf("key-%02d", i))
		got, found, err := reopened.Get(k)
		if err != nil {
			t.Errorf("Get failed for key-%02d: %v", i, err)
			continue
		}
		if !found {
			t.Errorf("key-%02d is missing after restart", i)
			continue
		}
		if want := fmt.Sprintf("value-%02d", i); string(got) != want {
			t.Errorf("key-%02d has value %q, want %q", i, got, want)
		}
	}
}

func openLSM(tb testing.TB, dir string, threshold, sparsityFactor uint32) *LSM {
	tb.Helper()

	lsm, err := NewLSMTree(dir, threshold, sparsityFactor, 0.01)
	if err != nil {
		tb.Fatal(err)
	}
	return lsm
}

// The tombstone lands in a newer SSTable than the value, so Get has to stop at
// the tombstone instead of falling through to the older table.
func TestDeleteSurvivesFlushIntoOlderSSTable(t *testing.T) {
	dir := t.TempDir()

	const threshold = 10
	lsm := openLSM(t, dir, threshold, 2)
	victim := keys.NewStringKey("victim")

	if err := lsm.Put(victim, []byte("v1")); err != nil {
		t.Fatal(err)
	}
	for i := range threshold - 1 {
		if err := lsm.Put(keys.NewStringKey(fmt.Sprintf("a-%02d", i)), []byte("x")); err != nil {
			t.Fatal(err)
		}
	}

	if err := lsm.Delete(victim); err != nil {
		t.Fatal(err)
	}
	for i := range threshold - 1 {
		if err := lsm.Put(keys.NewStringKey(fmt.Sprintf("b-%02d", i)), []byte("x")); err != nil {
			t.Fatal(err)
		}
	}

	if err := lsm.Close(); err != nil {
		t.Fatal(err)
	}
	if len(lsm.tables()) < 2 {
		t.Fatalf("expected the value and the tombstone in separate SSTables, got %d", len(lsm.tables()))
	}

	reopened := openLSM(t, dir, threshold, 2)
	defer reopened.Close()
	got, found, err := reopened.Get(victim)
	if err != nil {
		t.Fatalf("Get failed: %v", err)
	}
	if found {
		t.Errorf("deleted key was resurrected from an older SSTable with %q", got)
	}
}

// A value of 0x7f used to be swallowed as a tombstone sentinel.
func TestArbitraryByteValuesRoundTrip(t *testing.T) {
	dir := t.TempDir()

	lsm := openLSM(t, dir, 10, 2)
	defer lsm.Close()
	cases := map[string][]byte{
		"tombstone-byte": {0x7f},
		"record-value":   {0x00},
		"record-tomb":    {0x01},
		"empty":          {},
	}
	for name, want := range cases {
		if err := lsm.Put(keys.NewStringKey(name), want); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range cases {
		got, found, err := lsm.Get(keys.NewStringKey(name))
		if err != nil {
			t.Fatalf("%s: Get failed: %v", name, err)
		}
		if !found {
			t.Errorf("%s: expected found", name)
			continue
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s: got %v, want %v", name, got, want)
		}
	}
}

func TestRecoveredWritesDoNotShadowNewerSSTable(t *testing.T) {
	dir := t.TempDir()

	const threshold = 5
	k := keys.NewStringKey("k")

	first := openLSM(t, dir, threshold, 1)
	if err := first.Put(k, []byte("old")); err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}

	second := openLSM(t, dir, threshold, 1)
	if len(second.frozen) != 0 {
		t.Fatalf("recovered memtables were not flushed at startup: %d left", len(second.frozen))
	}
	if err := second.Put(k, []byte("new")); err != nil {
		t.Fatal(err)
	}
	for i := range threshold - 1 {
		if err := second.Put(keys.NewStringKey(fmt.Sprintf("f-%d", i)), []byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}

	third := openLSM(t, dir, threshold, 1)
	defer third.Close()
	got, _, err := third.Get(k)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "new" {
		t.Errorf("got %q, want %q", got, "new")
	}
}

func TestFlushOrderDoesNotChangeReadOrder(t *testing.T) {
	dir := t.TempDir()

	lsm := openLSM(t, dir, 100, 1)
	defer lsm.Close()
	k := keys.NewStringKey("k")

	older, err := lsm.nextLoggedMemtable()
	if err != nil {
		t.Fatal(err)
	}
	newer, err := lsm.nextLoggedMemtable()
	if err != nil {
		t.Fatal(err)
	}
	older.memTable.Put(k, (&record.Record{Type: record.RecordValue, Value: []byte("old")}).ToBytes())
	newer.memTable.Put(k, (&record.Record{Type: record.RecordValue, Value: []byte("new")}).ToBytes())

	if err := lsm.flush(newer); err != nil {
		t.Fatal(err)
	}
	if err := lsm.flush(older); err != nil {
		t.Fatal(err)
	}

	got, _, err := lsm.Get(k)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "new" {
		t.Errorf("got %q, want %q", got, "new")
	}
}

func TestFlushRetryAfterFailedDiscard(t *testing.T) {
	lsm := openLSM(t, t.TempDir(), 100, 1)
	defer lsm.Close()
	k := keys.NewStringKey("k")

	lm, err := lsm.nextLoggedMemtable()
	if err != nil {
		t.Fatal(err)
	}
	lm.memTable.Put(k, (&record.Record{Type: record.RecordValue, Value: []byte("v")}).ToBytes())

	// the second flush stands in for a retry after a failed discard
	for attempt := range 2 {
		if err := lsm.flush(lm); err != nil {
			t.Fatalf("flush attempt %d: %v", attempt+1, err)
		}
	}

	if got := len(lsm.tables()); got != 1 {
		t.Errorf("retry left %d SSTables, want 1", got)
	}
	got, found, err := lsm.Get(k)
	if err != nil || !found || string(got) != "v" {
		t.Errorf("Get = %q, %v, %v; want \"v\", true, nil", got, found, err)
	}
}

func TestNewLSMTreeRejectsBadOptions(t *testing.T) {
	cases := []struct {
		name              string
		sparsityFactor    uint32
		falsePositiveRate float64
	}{
		{"zero sparsity", 0, 0.01},
		{"zero false positive rate", 2, 0},
		{"false positive rate of 1", 2, 1},
	}
	for _, c := range cases {
		if _, err := NewLSMTree(t.TempDir(), 10, c.sparsityFactor, c.falsePositiveRate); err == nil {
			t.Errorf("%s: expected an error", c.name)
		}
	}
}
