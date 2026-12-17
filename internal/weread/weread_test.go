// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

package weread

import (
	"crypto/aes"
	"strings"
	"testing"
)

// TestGenSignatureGolden pins the byte-exact signature against the value
// produced by the APK's libencrypt.so under Unicorn emulation for the same
// input keys.
func TestGenSignatureGolden(t *testing.T) {
	keys := []string{"5ecdcfd7f", "123456789", "1734352800", "abcdef0123456789abcdef0123456789"}
	got := GenSignature(keys)
	want := "caacbd38a8430eb8c957b02c913c6dc8edc09449ce13605abdd866923859fd61"
	if got != want {
		t.Fatalf("GenSignature = %s, want %s", got, want)
	}
}

func TestDeviceIDFormat(t *testing.T) {
	p := DefaultDeviceProfile()
	id := p.DeviceID()
	if !strings.HasPrefix(id, "35") {
		t.Fatalf("deviceId %q missing 35 prefix", id)
	}
	if len(id) != 38 {
		t.Fatalf("deviceId len = %d, want 38", len(id))
	}
	for _, r := range id {
		if r < '0' || r > '9' {
			t.Fatalf("deviceId %q non-numeric", id)
		}
	}
	if id2 := p.DeviceID(); id2 != id {
		t.Fatalf("deviceId not deterministic")
	}
}

func TestRemapTableLoaded(t *testing.T) {
	// table must map printable ASCII to non-zero values and be a permutation
	var seen [256]bool
	for i, v := range remapTable {
		if seen[v] {
			t.Fatalf("remapTable duplicate value %#x at %d", v, i)
		}
		seen[v] = true
	}
}

func TestDecryptChapterRoundTrip(t *testing.T) {
	key := []byte("0123456789abcdef")
	plain := []byte("hello weread chapter content!!")
	// pad to block
	pad := 16 - len(plain)%16
	for i := 0; i < pad; i++ {
		plain = append(plain, byte(pad))
	}
	// encrypt manually with iv=key
	block := newTestCipher(t, key)
	iv := make([]byte, 16)
	copy(iv, key)
	ct := make([]byte, len(plain))
	for i := 0; i < len(plain); i += 16 {
		for j := 0; j < 16; j++ {
			ct[i+j] = plain[i+j] ^ iv[j]
		}
		block.Encrypt(ct[i:i+16], ct[i:i+16])
		copy(iv, ct[i:i+16])
	}
	got, err := DecryptChapter(key, ct)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "hello weread chapter content!!" {
		t.Fatalf("decrypt = %q", got)
	}
}

func newTestCipher(t *testing.T, key []byte) interface {
	Encrypt(dst, src []byte)
} {
	t.Helper()
	b, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestInstallIDFormatAndLength(t *testing.T) {
	p := DefaultDeviceProfile()
	for range 8 {
		id := p.InstallID()
		if len(id) != 2+7+8+19 {
			t.Fatalf("len(InstallID) = %d, want 36: %q", len(id), id)
		}
		if id[:2] != "31" {
			t.Fatalf("InstallID prefix = %q", id[:2])
		}
	}
}
