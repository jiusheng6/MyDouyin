package comic

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"hash"
	"io"
	"strings"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
)

func handleConvertMessage(msg map[string]any) (any, error) {
	typ, _ := msg["type"].(string)
	isEncode, _ := msg["isEncode"].(bool)

	switch typ {
	case "utf8":
		if isEncode {
			s, _ := msg["value"].(string)
			return []byte(s), nil
		}
		b, err := anyToBytes(msg["value"])
		if err != nil {
			return nil, err
		}
		return string(b), nil

	case "gbk":
		if isEncode {
			s, _ := msg["value"].(string)
			out, _, err := transform.Bytes(simplifiedchinese.GBK.NewEncoder(), []byte(s))
			if err != nil {
				return nil, fmt.Errorf("convert gbk encode: %w", err)
			}
			return out, nil
		}
		b, err := anyToBytes(msg["value"])
		if err != nil {
			return nil, err
		}
		out, err := io.ReadAll(transform.NewReader(bytes.NewReader(b), simplifiedchinese.GBK.NewDecoder()))
		if err != nil {
			return nil, fmt.Errorf("convert gbk decode: %w", err)
		}
		return string(out), nil

	case "base64":
		if isEncode {
			b, err := anyToBytes(msg["value"])
			if err != nil {
				return nil, err
			}
			return base64.StdEncoding.EncodeToString(b), nil
		}
		s, _ := msg["value"].(string)
		b, err := decodeBase64Flexible(s)
		if err != nil {
			return nil, fmt.Errorf("convert base64 decode: %w", err)
		}
		return b, nil

	case "hex":
		b, err := anyToBytes(msg["value"])
		if err != nil {
			return nil, err
		}
		return hex.EncodeToString(b), nil

	case "md5":
		b, err := anyToBytes(msg["value"])
		if err != nil {
			return nil, err
		}
		sum := md5.Sum(b)
		return append([]byte(nil), sum[:]...), nil

	case "sha1":
		b, err := anyToBytes(msg["value"])
		if err != nil {
			return nil, err
		}
		sum := sha1.Sum(b)
		return append([]byte(nil), sum[:]...), nil

	case "sha256":
		b, err := anyToBytes(msg["value"])
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(b)
		return append([]byte(nil), sum[:]...), nil

	case "sha512":
		b, err := anyToBytes(msg["value"])
		if err != nil {
			return nil, err
		}
		sum := sha512.Sum512(b)
		return append([]byte(nil), sum[:]...), nil

	case "hmac":
		key, err := anyToBytes(msg["key"])
		if err != nil {
			return nil, err
		}
		val, err := anyToBytes(msg["value"])
		if err != nil {
			return nil, err
		}
		hashName, _ := msg["hash"].(string)
		hFn, err := selectHash(hashName)
		if err != nil {
			return nil, err
		}
		mac := hmac.New(hFn, key)
		_, _ = mac.Write(val)
		sum := mac.Sum(nil)
		if isString, _ := msg["isString"].(bool); isString {
			return hex.EncodeToString(sum), nil
		}
		return sum, nil

	case "aes-ecb":
		val, err := anyToBytes(msg["value"])
		if err != nil {
			return nil, err
		}
		key, err := anyToBytes(msg["key"])
		if err != nil {
			return nil, err
		}
		if isEncode {
			return aesECBEncrypt(val, key)
		}
		return aesECBDecrypt(val, key)

	case "aes-cbc":
		val, err := anyToBytes(msg["value"])
		if err != nil {
			return nil, err
		}
		key, err := anyToBytes(msg["key"])
		if err != nil {
			return nil, err
		}
		iv, err := anyToBytes(msg["iv"])
		if err != nil {
			return nil, err
		}
		if isEncode {
			return aesCBCEncrypt(val, key, iv)
		}
		return aesCBCDecrypt(val, key, iv)

	case "aes-cfb":
		val, err := anyToBytes(msg["value"])
		if err != nil {
			return nil, err
		}
		key, err := anyToBytes(msg["key"])
		if err != nil {
			return nil, err
		}
		iv, err := anyToBytes(msg["iv"])
		if err != nil {
			return nil, err
		}
		blockSize := asInt(msg["blockSize"])
		return aesCFBCrypt(val, key, iv, blockSize, isEncode)

	case "aes-ofb":
		val, err := anyToBytes(msg["value"])
		if err != nil {
			return nil, err
		}
		key, err := anyToBytes(msg["key"])
		if err != nil {
			return nil, err
		}
		iv, err := anyToBytes(msg["iv"])
		if err != nil {
			return nil, err
		}
		blockSize := asInt(msg["blockSize"])
		return aesOFBCrypt(val, key, iv, blockSize)

	case "rsa":
		val, err := anyToBytes(msg["value"])
		if err != nil {
			return nil, err
		}
		keyStr, _ := msg["key"].(string)
		return rsaDecryptPKCS1(val, keyStr)

	default:
		return nil, fmt.Errorf("convert: unsupported type %q", typ)
	}
}

func anyToBytes(v any) ([]byte, error) {
	switch x := v.(type) {
	case nil:
		return []byte{}, nil
	case []byte:
		return x, nil
	case string:
		return []byte(x), nil
	case []any:
		out := make([]byte, len(x))
		for i, item := range x {
			out[i] = byte(asInt(item))
		}
		return out, nil
	default:
		return nil, fmt.Errorf("convert: cannot convert %T to bytes", v)
	}
}

func decodeBase64Flexible(s string) ([]byte, error) {
	clean := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' || r == '\r' || r == '\n' {
			return -1
		}
		return r
	}, s)
	if clean == "" {
		return []byte{}, nil
	}
	// Support URL-safe base64 characters if present.
	if strings.ContainsAny(clean, "-_") {
		clean = strings.NewReplacer("-", "+", "_", "/").Replace(clean)
	}
	if m := len(clean) % 4; m != 0 {
		clean += strings.Repeat("=", 4-m)
	}
	return base64.StdEncoding.DecodeString(clean)
}

func selectHash(name string) (func() hash.Hash, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "md5":
		return md5.New, nil
	case "sha1", "sha-1":
		return sha1.New, nil
	case "sha256", "sha-256":
		return sha256.New, nil
	case "sha512", "sha-512":
		return sha512.New, nil
	default:
		return nil, fmt.Errorf("convert: unsupported hash %q", name)
	}
}

func pkcs7Pad(src []byte, blockSize int) []byte {
	pad := blockSize - (len(src) % blockSize)
	out := make([]byte, len(src)+pad)
	copy(out, src)
	for i := len(src); i < len(out); i++ {
		out[i] = byte(pad)
	}
	return out
}

func aesECBEncrypt(plain, key []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	bs := block.BlockSize()
	src := plain
	// Match Venera's raw ECBBlockCipher: block-aligned input encrypts verbatim
	// without appending an extra block; non-aligned input pads to block size.
	if len(src) == 0 || len(src)%bs != 0 {
		src = pkcs7Pad(src, bs)
	}
	out := make([]byte, len(src))
	for i := 0; i < len(src); i += bs {
		block.Encrypt(out[i:i+bs], src[i:i+bs])
	}
	return out, nil
}

func aesECBDecrypt(ciphertext, key []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	bs := block.BlockSize()
	if len(ciphertext) == 0 || len(ciphertext)%bs != 0 {
		return nil, errors.New("convert: AES-ECB ciphertext not a multiple of block size")
	}
	// Match Venera's raw ECBBlockCipher: never auto-strip PKCS7 padding so
	// sources that inspect trailing pad bytes (e.g. ccc.js, jm.js) work verbatim.
	out := make([]byte, len(ciphertext))
	for i := 0; i < len(ciphertext); i += bs {
		block.Decrypt(out[i:i+bs], ciphertext[i:i+bs])
	}
	return out, nil
}

func aesCBCEncrypt(plain, key, iv []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	bs := block.BlockSize()
	if len(iv) != bs {
		return nil, fmt.Errorf("convert: AES-CBC IV length %d != %d", len(iv), bs)
	}
	src := plain
	if len(src) == 0 || len(src)%bs != 0 {
		src = pkcs7Pad(src, bs)
	}
	out := make([]byte, len(src))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(out, src)
	return out, nil
}

func aesCBCDecrypt(ciphertext, key, iv []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	bs := block.BlockSize()
	if len(iv) != bs {
		return nil, fmt.Errorf("convert: AES-CBC IV length %d != %d", len(iv), bs)
	}
	if len(ciphertext) == 0 || len(ciphertext)%bs != 0 {
		return nil, errors.New("convert: AES-CBC ciphertext not a multiple of block size")
	}
	// Match Venera's raw CBCBlockCipher: never auto-strip PKCS7 padding.
	out := make([]byte, len(ciphertext))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(out, ciphertext)
	return out, nil
}

func normalizeFeedbackSize(blockSize int) int {
	if blockSize <= 0 {
		return aes.BlockSize
	}
	// Accept either byte size (1..16) or bit size (e.g. 64, 128).
	if blockSize > aes.BlockSize && blockSize%8 == 0 && blockSize/8 <= aes.BlockSize {
		return blockSize / 8
	}
	if blockSize > aes.BlockSize {
		return aes.BlockSize
	}
	return blockSize
}

func aesCFBCrypt(src, key, iv []byte, blockSize int, encrypt bool) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	if len(iv) != aes.BlockSize {
		return nil, fmt.Errorf("convert: AES-CFB IV length %d != %d", len(iv), aes.BlockSize)
	}
	seg := normalizeFeedbackSize(blockSize)
	out := make([]byte, len(src))
	if seg == aes.BlockSize {
		if encrypt {
			cipher.NewCFBEncrypter(block, iv).XORKeyStream(out, src)
		} else {
			cipher.NewCFBDecrypter(block, iv).XORKeyStream(out, src)
		}
		return out, nil
	}
	// General s-byte CFB (e.g. CFB-8 / CFB-64).
	shift := make([]byte, aes.BlockSize)
	copy(shift, iv)
	ks := make([]byte, aes.BlockSize)
	for pos := 0; pos < len(src); {
		block.Encrypt(ks, shift)
		n := seg
		if pos+n > len(src) {
			n = len(src) - pos
		}
		for i := 0; i < n; i++ {
			out[pos+i] = src[pos+i] ^ ks[i]
		}
		copy(shift, shift[n:])
		if encrypt {
			copy(shift[aes.BlockSize-n:], out[pos:pos+n])
		} else {
			copy(shift[aes.BlockSize-n:], src[pos:pos+n])
		}
		pos += n
	}
	return out, nil
}

func aesOFBCrypt(src, key, iv []byte, blockSize int) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	if len(iv) != aes.BlockSize {
		return nil, fmt.Errorf("convert: AES-OFB IV length %d != %d", len(iv), aes.BlockSize)
	}
	seg := normalizeFeedbackSize(blockSize)
	out := make([]byte, len(src))
	if seg == aes.BlockSize {
		cipher.NewOFB(block, iv).XORKeyStream(out, src)
		return out, nil
	}
	shift := make([]byte, aes.BlockSize)
	copy(shift, iv)
	ks := make([]byte, aes.BlockSize)
	for pos := 0; pos < len(src); {
		block.Encrypt(ks, shift)
		n := seg
		if pos+n > len(src) {
			n = len(src) - pos
		}
		for i := 0; i < n; i++ {
			out[pos+i] = src[pos+i] ^ ks[i]
		}
		copy(shift, shift[n:])
		copy(shift[aes.BlockSize-n:], ks[:n])
		pos += n
	}
	return out, nil
}

func rsaDecryptPKCS1(ciphertext []byte, keyStr string) ([]byte, error) {
	priv, err := parseRSAPrivateKey(keyStr)
	if err != nil {
		return nil, err
	}
	keySize := priv.Size()
	if len(ciphertext) == 0 {
		return []byte{}, nil
	}
	if len(ciphertext) <= keySize {
		return rsa.DecryptPKCS1v15(rand.Reader, priv, ciphertext)
	}
	if len(ciphertext)%keySize != 0 {
		return nil, fmt.Errorf("convert: RSA ciphertext length %d not a multiple of key size %d", len(ciphertext), keySize)
	}
	var out bytes.Buffer
	for i := 0; i < len(ciphertext); i += keySize {
		chunk, err := rsa.DecryptPKCS1v15(rand.Reader, priv, ciphertext[i:i+keySize])
		if err != nil {
			return nil, err
		}
		out.Write(chunk)
	}
	return out.Bytes(), nil
}

func parseRSAPrivateKey(raw string) (*rsa.PrivateKey, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("convert: empty RSA key")
	}
	var der []byte
	if block, _ := pem.Decode([]byte(raw)); block != nil {
		der = block.Bytes
	} else {
		b, err := decodeBase64Flexible(raw)
		if err != nil {
			return nil, fmt.Errorf("convert: decode RSA key: %w", err)
		}
		der = b
	}
	if k, err := x509.ParsePKCS1PrivateKey(der); err == nil {
		return k, nil
	}
	parsed, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return nil, fmt.Errorf("convert: parse RSA private key: %w", err)
	}
	rsaKey, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("convert: PKCS8 key is not RSA")
	}
	return rsaKey, nil
}
