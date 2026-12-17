// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

package plugin

import (
	"context"
	"crypto/md5"
	"strconv"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// compileWeRead compiles the embedded mywxread bundle against mux.
func compileWeRead(t *testing.T, mux http.Handler) *scriptInstance {
	t.Helper()
	sub, err := fs.Sub(builtinFS, "builtin/weread")
	if err != nil {
		t.Fatalf("fs.Sub builtin/weread: %v", err)
	}
	m, err := readManifestFromFS(sub, true, "")
	if err != nil {
		t.Fatalf("manifest: %v", err)
	}
	if !m.HasCapability(CapReader) {
		t.Fatalf("reader capability missing: %v", m.Capabilities)
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	cp, err := compilePluginFS(m, sub)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	inst, err := newScriptInstance(m, RuntimeConfig{BaseURL: srv.URL}, nil, cp)
	if err != nil {
		t.Fatalf("newScriptInstance: %v", err)
	}
	t.Cleanup(func() { _ = inst.Close() })
	return inst
}

func TestWeReadCompilesAndReadsChapter(t *testing.T) {
	// 端到端 mock：正链路加密由插件内 encryptDT 测试镜像覆盖，这里验证
	// 编译、hook 解析、空书架与未登录通路不 panic。
	mux := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/web/user":
			json.NewEncoder(w).Encode(map[string]any{"errCode": -2012, "errMsg": "登录超时"})
		case strings.HasPrefix(r.URL.Path, "/web/book/chapter/"):
			w.Write([]byte("{}"))
		case r.URL.Path == "/web/book/info":
			json.NewEncoder(w).Encode(map[string]any{
				"errCode": 0, "bookId": "b1", "title": "书", "format": "epub", "cover": "",
			})
		case r.URL.Path == "/web/book/chapterInfos":
			json.NewEncoder(w).Encode(map[string]any{
				"errCode": 0,
				"data": []map[string]any{{
					"bookId": "b1",
					"updated": []map[string]any{
						{"chapterUid": 1, "title": "第一章"},
						{"chapterUid": 2, "title": "第二章"},
					},
				}},
			})
		default:
			json.NewEncoder(w).Encode(map[string]any{"errCode": 0})
		}
	})
	inst := compileWeRead(t, mux)

	// detail：目录映射
	d, err := inst.Detail(context.Background(), "b1")
	if err != nil {
		t.Fatalf("detail: %v", err)
	}
	if d.Card.Title != "书" || d.TotalEpisodeCount != 2 {
		t.Fatalf("detail = %+v", d.Card)
	}

	// episodes
	eps, err := inst.Episodes(context.Background(), "b1", 0, 10)
	if err != nil {
		t.Fatalf("episodes: %v", err)
	}
	if len(eps.Episodes) != 2 || eps.Episodes[0].ID != "1" {
		t.Fatalf("episodes = %+v", eps)
	}

	// readChapter：空 {} 碎片 → locked（scriptInstance 直接实现 ChapterReader）
	ch, err := inst.ReadChapter(context.Background(), "b1", "1")
	if err != nil {
		t.Fatalf("readChapter: %v", err)
	}
	if !ch.Locked || ch.ItemID != "1" || ch.NextID != "2" {
		t.Fatalf("chapter = %+v", ch)
	}
}

// --- wire-level encrypted fixture ---

// wxrEncryptDT is the inverse permutation of the reader's dT scramble, used
// to build server-side fixtures: identical to internal/weread's test helper.
func wxrEncryptDT(plain string) string {
	b64 := wxrB64Encode([]byte(plain))
	s := []byte(b64)
	pos := wxrDTPositions(string(s))
	for i := 1; i < len(pos); i += 2 {
		for j := 1; j >= 0; j-- {
			a, b := pos[i]+j, pos[i-1]+j
			if a < len(s) && b < len(s) {
				s[a], s[b] = s[b], s[a]
			}
		}
	}
	return "P" + string(s)
}

func wxrB64Encode(b []byte) string {
	const alpha = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	out := make([]byte, 0, (len(b)+2)/3*4)
	for i := 0; i < len(b); i += 3 {
		var n uint32
		rem := len(b) - i
		n = uint32(b[i]) << 16
		if rem > 1 {
			n |= uint32(b[i+1]) << 8
		}
		if rem > 2 {
			n |= uint32(b[i+2])
		}
		out = append(out, alpha[(n>>18)&63], alpha[(n>>12)&63])
		if rem > 1 {
			out = append(out, alpha[(n>>6)&63])
		} else {
			out = append(out, '=')
		}
		if rem > 2 {
			out = append(out, alpha[n&63])
		} else {
			out = append(out, '=')
		}
	}
	return string(out)
}

// wxrDTPositions mirrors webcrypto.go dtPositions exactly.
func wxrDTPositions(s string) []int {
	n := len(s)
	if n < 4 {
		return nil
	}
	if n < 11 {
		return []int{0, 2}
	}
	cnt := (n + 9) / 10
	if cnt > 4 {
		cnt = 4
	}
	var digits strings.Builder
	for i := n - 1; i > n-1-cnt; i-- {
		bin := strconv.FormatInt(int64(s[i]), 2)
		v, err := strconv.ParseInt(bin, 4, 32)
		if err != nil {
			v = 0
		}
		digits.WriteString(strconv.FormatInt(v, 10))
	}
	limit := n - cnt - 2
	if limit <= 0 {
		return nil
	}
	w := len(strconv.Itoa(limit))
	ds := digits.String()
	out := make([]int, 0, 10)
	for off := 0; len(out) < 10 && off+w < len(ds); off += w {
		v, err := strconv.Atoi(ds[off : off+w])
		if err != nil {
			v = 0
		}
		out = append(out, v%limit)
		end := off + 1 + w
		if end > len(ds) {
			end = len(ds)
		}
		if off+1 < len(ds) {
			v2, err := strconv.Atoi(ds[off+1 : end])
			if err != nil {
				v2 = 0
			}
			out = append(out, v2%limit)
		}
	}
	return out
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	d := ""
	for v > 0 {
		d = string(rune('0'+v%10)) + d
		v /= 10
	}
	return d
}

func atoiSafe(s string) int {
	v := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			break
		}
		v = v*10 + int(c-'0')
	}
	return v
}

func wxrMakeFrag(ciphertext string) string {
	sum := md5hexUpper(ciphertext)
	return sum + ciphertext
}

func md5hexUpper(s string) string {
	h := md5SumHex(s)
	out := make([]byte, len(h))
	for i, c := range []byte(h) {
		if c >= 'a' && c <= 'f' {
			out[i] = c - 32
		} else {
			out[i] = c
		}
	}
	return string(out)
}

func md5SumHex(s string) string {
	sum := md5sum([]byte(s))
	const hexd = "0123456789abcdef"
	out := make([]byte, 32)
	for i, b := range sum {
		out[i*2] = hexd[b>>4]
		out[i*2+1] = hexd[b&15]
	}
	return string(out)
}

func md5sum(b []byte) [16]byte {
	return md5.Sum(b)
}

// TestWeReadWireDecryptsEncryptedFragments serves real-shaped encrypted
// fragments and requires the sandboxed plugin to decrypt them into text.
func TestWeReadWireDecryptsEncryptedFragments(t *testing.T) {
	plain := "<html><body><h1>标题一</h1><p>第一段正文内容。</p><p>第二段正文内容。</p></body></html>"
	full := wxrEncryptDT(plain)
	half := len(full) / 2
	frag := func(s string) string { return wxrMakeFrag(s) }
	mux := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/web/book/chapter/e_0":
			w.Write([]byte(frag(full[:half])))
		case "/web/book/chapter/e_1":
			w.Write([]byte(frag(full[half:])))
		case "/web/book/info":
			json.NewEncoder(w).Encode(map[string]any{
				"errCode": 0, "bookId": "b1", "title": "书", "format": "epub",
			})
		case "/web/book/chapterInfos":
			json.NewEncoder(w).Encode(map[string]any{
				"errCode": 0,
				"data": []map[string]any{{
					"bookId":  "b1",
					"updated": []map[string]any{{"chapterUid": 7, "title": "第七章"}},
				}},
			})
		default:
			w.Write([]byte("{}"))
		}
	})
	inst := compileWeRead(t, mux)
	ch, err := inst.ReadChapter(context.Background(), "b1", "7")
	if err != nil {
		t.Fatalf("readChapter: %v", err)
	}
	if ch.Locked {
		t.Fatalf("chapter locked unexpectedly: %+v", ch)
	}
	if len(ch.Paragraphs) != 3 {
		t.Fatalf("paragraphs = %v", ch.Paragraphs)
	}
	if ch.Paragraphs[0] != "标题一" || ch.Paragraphs[1] != "第一段正文内容。" {
		t.Fatalf("paragraphs = %v", ch.Paragraphs)
	}
}
