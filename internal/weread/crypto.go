// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

package weread

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"fmt"
	"net/url"
	"strconv"
)

// ChapterKey calls GET /book/getDecryptKey via the app API, which wraps
// nativeDecryptKey(vid, bookId, chapterUid) server-side.
func (c *Client) ChapterKey(ctx context.Context, bookID string, chapterUID int) ([]byte, error) {
	q := url.Values{"bookId": {bookID}, "chapterUid": {strconv.Itoa(chapterUID)}}
	var out struct {
		Key string `json:"key"`
	}
	if err := c.appGet(ctx, "/book/getDecryptKey", q, &out); err != nil {
		return nil, err
	}
	if out.Key == "" {
		return nil, fmt.Errorf("weread: empty decrypt key")
	}
	return []byte(out.Key), nil
}

// DecryptChapter applies AES-128-CBC with PKCS7 unpadding to an encrypted
// chapter fragment fetched by DownloadChapter.
func DecryptChapter(key, ciphertext []byte) ([]byte, error) {
	if len(key) != aes.BlockSize {
		return nil, fmt.Errorf("weread: decrypt key must be 16 bytes, got %d", len(key))
	}
	if len(ciphertext) == 0 || len(ciphertext)%aes.BlockSize != 0 {
		return nil, fmt.Errorf("weread: ciphertext len %d not block aligned", len(ciphertext))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	// The APK derives IV from the key bytes (first 16 bytes of the per-chapter
	// key material act as IV in the nativeDecrypt flow).
	iv := make([]byte, aes.BlockSize)
	copy(iv, key[:aes.BlockSize])
	out := make([]byte, len(ciphertext))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(out, ciphertext)
	// PKCS7 unpad
	if len(out) == 0 {
		return nil, fmt.Errorf("weread: empty plaintext")
	}
	pad := int(out[len(out)-1])
	if pad < 1 || pad > aes.BlockSize || pad > len(out) {
		return nil, fmt.Errorf("weread: bad padding %d", pad)
	}
	for _, b := range out[len(out)-pad:] {
		if int(b) != pad {
			return nil, fmt.Errorf("weread: padding mismatch")
		}
	}
	return out[:len(out)-pad], nil
}
