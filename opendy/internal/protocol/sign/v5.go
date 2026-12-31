package sign

import (
	"crypto/md5"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math/bits"
)

// v04.10.05 (Douyin 41.7.0 libmetasec_ml.so) pure-Go headers verified against
// the App's own SDK output.
const (
	v5AppID     = "1128"
	v5LicenseID = "1588093228"
	v5SDKCode   = 0x040a0500
)

// ArgusV5 is the X-Argus value the v04.10.05 SDK emits next to X-Medusa. The
// full Argus payload lives inside X-Medusa on this version, so X-Argus itself
// is only base64(le32(khronos)). Do not pair it with legacy-only signing.
func ArgusV5(khronos uint32) string {
	return base64.StdEncoding.EncodeToString(binary.LittleEndian.AppendUint32(nil, khronos))
}

// HeliosV5 builds X-Helios for Douyin v04.10.05: a 34-round ARX cipher over
// "<khronos>-1588093228-1128" with PKCS#7 padding, keyed by md5(le32(random)||"1128").
func HeliosV5(khronos, random uint32) string {
	seed := md5.Sum(append(binary.LittleEndian.AppendUint32(nil, random), v5AppID...))
	ascii := []byte(hex.EncodeToString(seed[:]))
	words := make([]uint64, 4)
	for i := range words {
		words[i] = binary.LittleEndian.Uint64(ascii[i*8:])
	}
	table := make([]uint64, 0, 36)
	table = append(table, words[0])
	b0, b8 := words[0], words[1]
	queue := append([]uint64(nil), words[2:]...)
	for i := uint64(0); i < 34; i++ {
		x8 := (bits.RotateLeft64(b8, -8) + b0) ^ i
		queue = append(queue, x8)
		x8 ^= bits.RotateLeft64(b0, 3)
		table = append(table, x8)
		b0, b8 = x8, queue[0]
		queue = queue[1:]
	}

	text := []byte(fmt.Sprintf("%d-%s-%s", khronos, v5LicenseID, v5AppID))
	text = pkcs7(text)
	out := binary.LittleEndian.AppendUint32(nil, random)
	for at := 0; at < len(text); at += 16 {
		a := binary.LittleEndian.Uint64(text[at:])
		b := binary.LittleEndian.Uint64(text[at+8:])
		for _, key := range table[:34] {
			b = key ^ (a + bits.RotateLeft64(b, -8))
			a = b ^ bits.RotateLeft64(a, 3)
		}
		out = binary.LittleEndian.AppendUint64(out, a)
		out = binary.LittleEndian.AppendUint64(out, b)
	}
	return base64.StdEncoding.EncodeToString(out)
}

// GorgonV5 builds X-Gorgon 8404 for Douyin v04.10.05. random's low 16 bits are
// carried in bytes 2-3 of the header. flags is message field 10's first two
// bytes ({0x08, 0x10} under the emulator, {0x00, 0x00} on a clean device).
func GorgonV5(query string, body []byte, hasBody bool, khronos uint32, random uint32, flags [2]byte) string {
	qsum := md5.Sum([]byte(query))
	binput := [4]byte{}
	if hasBody {
		bsum := md5.Sum(body)
		copy(binput[:], bsum[:4])
	}
	input := make([]byte, 0, 20)
	input = append(input, qsum[:4]...)
	input = append(input, binput[:]...)
	input = append(input, 0, 0, 0, 0)
	input = binary.LittleEndian.AppendUint32(input, v5SDKCode)
	input = binary.BigEndian.AppendUint32(input, khronos)

	key := []byte{0x4a, flags[0], 0x16, byte(random >> 8), 0x47, 0x6c, flags[1], byte(random)}
	out := rc4GorgonV5(input, key)
	for i := range out {
		next := out[0]
		if i+1 < len(out) {
			next = out[i+1]
		}
		swapped := (out[i] << 4) | (out[i] >> 4)
		out[i] = ^(bits.Reverse8(swapped^next) ^ 20)
	}
	result := []byte{0x84, 0x04, byte(random), byte(random >> 8), flags[0], flags[1]}
	result = append(result, out...)
	return hex.EncodeToString(result)
}

// rc4GorgonV5 runs the KSA/PRGA variant the SDK's Gorgon uses.
func rc4GorgonV5(data, key []byte) []byte {
	var s [256]byte
	for i := range s {
		s[i] = byte(i)
	}
	j := 0
	for i := 0; i < 256; i++ {
		j = (j + int(s[i]) + int(key[i%len(key)])) & 255
		s[i] = s[j]
	}
	out := make([]byte, 0, len(data))
	i := 0
	for _, value := range data {
		i = (i + 1) & 255
		x := s[i]
		j = (j + int(x)) & 255
		y := s[j]
		s[i] = y
		out = append(out, value^s[(int(y)+int(y))&255])
	}
	return out
}
