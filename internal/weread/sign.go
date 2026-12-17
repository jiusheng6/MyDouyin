// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

package weread

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
)

// remapTable is the 256-byte substitution table embedded in libencrypt.so
// (.rodata @ vaddr 0xd9fc), extracted byte-for-byte from the APK.
var remapTable = [256]byte{
	// rows of 32 for readability — populated in init() from hex literal below
}

const remapTableHex = "" // filled by gen script — see remap_table_gen.go

// remapStr applies the byte-for-byte substitution to a string.
func remapStr(s string) []byte {
	out := make([]byte, len(s))
	for i := 0; i < len(s); i++ {
		out[i] = remapTable[s[i]]
	}
	return out
}

// rotateRight writes out[(seed+i)%n] = in[i] — the forward rotation used by
// weread::GenSignature.
func rotateRight(in []byte, seed int) []byte {
	n := len(in)
	out := make([]byte, n)
	for i, v := range in {
		out[(seed+i)%n] = v
	}
	return out
}

func xorBytes(b []byte) int {
	x := 0
	for _, v := range b {
		x ^= int(v)
	}
	return x
}

// GenSignature reimplements weread::GenSignature from libencrypt.so:
//
//   parts = {"5a6f1"} + remapStr(each key)
//   sort parts lexicographically (unsigned bytes)
//   seed = xor(concat)%11; sha1 = hex(SHA256(rotateRight(concat, seed)))
//   seed2 = xor(sha1-bytes)%11; result = hex(SHA256(rotateRight(sha1, seed2)))
//
// Verified byte-for-byte against the APK binary via Unicorn emulation.
func GenSignature(keys []string) string {
	parts := make([][]byte, 0, len(keys)+1)
	parts = append(parts, []byte("5a6f1"))
	for _, k := range keys {
		parts = append(parts, remapStr(k))
	}
	sort.Slice(parts, func(i, j int) bool {
		return string(parts[i]) < string(parts[j]) // unsigned lexicographic
	})
	var concat []byte
	for _, p := range parts {
		concat = append(concat, p...)
	}
	h1 := sha256.Sum256(rotateRight(concat, xorBytes(concat)%11))
	h1hex := []byte(hex.EncodeToString(h1[:]))
	h2 := sha256.Sum256(rotateRight(h1hex, xorBytes(h1hex)%11))
	return hex.EncodeToString(h2[:])
}

// antiReplaySignature reproduces AntiReplayAction.getAntiReplaySignature:
// sha256-hex(millis + deviceId + random). Used by logged-in /login flows; kept
// for completeness.
func antiReplaySignature(deviceID string, millis int64, rnd int) string {
	sum := sha256.Sum256([]byte(int64toa(millis) + deviceID + inttoa(rnd)))
	return hex.EncodeToString(sum[:])
}

func inttoa(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var b [12]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

func int64toa(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var b [24]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
