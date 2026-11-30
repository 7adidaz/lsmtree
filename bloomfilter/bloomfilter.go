package bloomfilter

import (
	"encoding/binary"
	"errors"
	"main/interfaces"
	"math"
)

type BloomFilter struct {
	size      uint32
	buckets   []uint64
	numHashes uint32
}

func NewBloomFilter(expectedItems uint32, falsePositiveRate float64) *BloomFilter {
	if falsePositiveRate <= 0.0 || falsePositiveRate >= 1.0 {
		panic("falsePositiveRate must be between 0 and 1 (exclusive)")
	}
	// expectedItems 0 would make m 0 and k NaN.
	if expectedItems == 0 {
		expectedItems = 1
	}

	// m = -(n * ln(p)) / (ln(2)^2)
	m := uint32(math.Ceil(-(float64(expectedItems) * math.Log(falsePositiveRate)) / (math.Ln2 * math.Ln2)))

	// k = (m / n) * ln(2)
	k := uint32(math.Ceil((float64(m) / float64(expectedItems)) * math.Ln2))
	return &BloomFilter{
		size:      m,
		buckets:   make([]uint64, (m+63)/64),
		numHashes: k,
	}
}

func (b *BloomFilter) ToBytes() []byte {
	buf := make([]byte, 8+8*len(b.buckets))
	binary.BigEndian.PutUint32(buf[0:4], b.size)
	binary.BigEndian.PutUint32(buf[4:8], b.numHashes)
	for i, bucket := range b.buckets {
		binary.BigEndian.PutUint64(buf[8+i*8:], bucket)
	}
	return buf
}

func FromBytes(data []byte) (*BloomFilter, error) {
	if len(data) < 8 {
		return nil, errors.New("bloomfilter: data too short")
	}
	size := binary.BigEndian.Uint32(data[0:4])
	numHashes := binary.BigEndian.Uint32(data[4:8])
	if size == 0 {
		return nil, errors.New("bloomfilter: size is zero")
	}

	if numHashes == 0 {
		return nil, errors.New("bloomfilter: numHashes is zero")
	}

	numBuckets := (int(size) + 63) / 64
	if len(data) != 8+8*numBuckets {
		return nil, errors.New("bloomfilter: data length does not match size")
	}

	buckets := make([]uint64, numBuckets)
	for i := range buckets {
		buckets[i] = binary.BigEndian.Uint64(data[8+i*8:])
	}

	return &BloomFilter{
		size:      size,
		buckets:   buckets,
		numHashes: numHashes,
	}, nil
}

func (b *BloomFilter) Insert(key interfaces.Comparable) {
	for _, hash := range key.Hash(b.numHashes) {
		position := hash % b.size
		bucketIdx := position / 64
		bitPos := position % 64

		b.buckets[bucketIdx] |= 1 << bitPos
	}
}

func (b *BloomFilter) Contains(key interfaces.Comparable) bool {
	for _, hash := range key.Hash(b.numHashes) {
		position := hash % b.size
		bucketIdx := position / 64
		bitPos := position % 64

		if (b.buckets[bucketIdx] & (1 << bitPos)) == 0 {
			return false
		}
	}

	return true
}
