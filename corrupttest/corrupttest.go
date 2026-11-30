// This file was written with the help of Claude Code.

// Package corrupttest holds the corrupt-input checks shared across packages.
package corrupttest

import (
	"slices"
	"testing"
)

// Decode is a FromBytes-style function reduced to its error.
type Decode func(data []byte) error

// DetectsBitFlips is for checksummed formats: every bit flip must error.
func DetectsBitFlips(t *testing.T, valid []byte, decode Decode) {
	t.Helper()
	eachBitFlip(valid, func(offset, bit int, corrupt []byte) {
		if decode(corrupt) == nil {
			t.Errorf("flipping bit %d of byte %d went undetected", bit, offset)
		}
	})
}

// DetectsTruncation requires every proper prefix to error.
func DetectsTruncation(t *testing.T, valid []byte, decode Decode) {
	t.Helper()
	for n := range len(valid) {
		if decode(slices.Clone(valid[:n])) == nil {
			t.Errorf("truncating to %d of %d bytes went undetected", n, len(valid))
		}
	}
}

// NeverPanics is for formats without a checksum: no bit flip or prefix may panic.
func NeverPanics(t *testing.T, valid []byte, decode Decode) {
	t.Helper()
	try := func(what string, n int, data []byte) {
		defer func() {
			if r := recover(); r != nil {
				t.Errorf("%s %d panicked: %v", what, n, r)
			}
		}()
		_ = decode(data)
	}

	eachBitFlip(valid, func(offset, _ int, corrupt []byte) {
		try("a bit flip in byte", offset, corrupt)
	})
	for n := range len(valid) {
		try("truncating to length", n, slices.Clone(valid[:n]))
	}
}

func eachBitFlip(valid []byte, visit func(offset, bit int, corrupt []byte)) {
	for offset := range valid {
		for bit := range 8 {
			corrupt := slices.Clone(valid)
			corrupt[offset] ^= 1 << bit
			visit(offset, bit, corrupt)
		}
	}
}
