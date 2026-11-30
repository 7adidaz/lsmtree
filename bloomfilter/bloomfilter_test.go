package bloomfilter_test

import (
	"crypto/rand"
	"encoding/binary"
	"main/bloomfilter"
	"main/corrupttest"
	"main/keys"
	"testing"
)

func randomUint32() uint32 {
	var b [4]byte
	_, err := rand.Read(b[:])
	if err != nil {
		panic("crypto/rand failed")
	}
	return binary.LittleEndian.Uint32(b[:])
}

func TestBasic(t *testing.T) {
	bf := bloomfilter.NewBloomFilter(500, 0.01)

	arr := []uint32{27, 18, 11, 8, 44, 29, 5, 90, 58, 53}
	for _, i := range arr {
		bf.Insert(keys.NewIntKey(i))
	}

	for _, i := range arr {
		if !bf.Contains(keys.NewIntKey(i)) {
			t.Errorf("error getting inserted element %d", i)
		}
	}
	if bf.Contains(keys.NewIntKey(15)) {
		t.Errorf("Error getting non inserted element %d", 15)
	}
}

func TestToBytesFromBytesRoundTrip(t *testing.T) {
	written := bloomfilter.NewBloomFilter(100, 0.01)
	for i := range uint32(100) {
		written.Insert(keys.NewIntKey(i * 3))
	}

	read, err := bloomfilter.FromBytes(written.ToBytes())
	if err != nil {
		t.Fatal(err)
	}

	// the decoded filter must answer exactly like the original, for
	// members and non-members alike
	for i := range uint32(300) {
		k := keys.NewIntKey(i)
		if got, want := read.Contains(k), written.Contains(k); got != want {
			t.Errorf("Contains(%d) = %v after round trip, want %v", i, got, want)
		}
	}
}

func TestFromBytesRejectsCorruptData(t *testing.T) {
	full := bloomfilter.NewBloomFilter(10, 0.01).ToBytes()

	for name, data := range map[string][]byte{
		"empty":            nil,
		"short header":     full[:4],
		"truncated bucket": full[:len(full)-3],
		"zero size":        make([]byte, 8),
		"zero numHashes":   append([]byte{0, 0, 0, 64, 0, 0, 0, 0}, make([]byte, 8)...),
	} {
		if _, err := bloomfilter.FromBytes(data); err == nil {
			t.Errorf("FromBytes accepted %s data", name)
		}
	}

	decode := func(data []byte) error {
		_, err := bloomfilter.FromBytes(data)
		return err
	}
	corrupttest.DetectsTruncation(t, full, decode)
	corrupttest.NeverPanics(t, full, decode)
}

func TestProbability(t *testing.T) {
	entriesNumb := 7000
	bf := bloomfilter.NewBloomFilter(10000, 0.5)

	inserted := make(map[uint32]struct{})
	nonInserted := make(map[uint32]struct{})

	for len(inserted) < entriesNumb/2 {
		n := randomUint32()
		if _, exists := inserted[n]; !exists {
			inserted[n] = struct{}{}
			bf.Insert(keys.NewIntKey(n))
		}
	}

	for len(nonInserted) < entriesNumb/2 {
		n := randomUint32()
		if _, exists := inserted[n]; !exists {
			nonInserted[n] = struct{}{}
		}
	}

	falsePositives := 0
	for n := range nonInserted {
		if bf.Contains(keys.NewIntKey(n)) {
			falsePositives++
		}
	}

	falsePositiveRate := float64(falsePositives) / float64(len(nonInserted)) * 100
	t.Logf("False positive rate: %.2f%% (%d out of %d items)",
		falsePositiveRate, falsePositives, len(nonInserted))
}
