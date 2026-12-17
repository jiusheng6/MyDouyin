// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

package weread

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newWebTestClient(t *testing.T, h http.Handler) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c, err := NewClient(Options{})
	if err != nil {
		t.Fatal(err)
	}
	c.webBase = srv.URL
	c.ImportCookie("wr_vid=12345; wr_skey=abc")
	return c
}

func TestUserParsesSignedInAccount(t *testing.T) {
	c := newWebTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/web/user" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if got := r.URL.Query().Get("userVid"); got != "12345" {
			t.Errorf("userVid = %q", got)
		}
		if got := r.Header.Get("Cookie"); got != "wr_vid=12345; wr_skey=abc" {
			t.Errorf("cookie = %q", got)
		}
		json.NewEncoder(w).Encode(map[string]interface{}{
			"errCode": 0, "userVid": 12345, "name": "读者甲", "avatar": "https://x",
		})
	}))
	u, err := c.User(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if u.VID != 12345 || u.Name != "读者甲" {
		t.Fatalf("user = %+v", u)
	}
}

func TestUserExpiredSessionMapsNeedLogin(t *testing.T) {
	c := newWebTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]interface{}{"errCode": -2012})
	}))
	_, err := c.User(context.Background())
	if err != errNeedLogin {
		t.Fatalf("err = %v, want errNeedLogin", err)
	}
}

func TestChapterInfosWebParsesUpdated(t *testing.T) {
	c := newWebTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/web/book/chapterInfos" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		var body struct {
			BookIds []string `json:"bookIds"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		if len(body.BookIds) != 1 || body.BookIds[0] != "b1" {
			t.Errorf("body = %+v", body)
		}
		json.NewEncoder(w).Encode(map[string]interface{}{
			"errCode": 0,
			"data": []map[string]interface{}{{
				"bookId": "b1",
				"updated": []map[string]interface{}{
					{"chapterUid": 1, "title": "第一章", "paid": 0},
					{"chapterUid": 2, "title": "第二章", "paid": 1},
				},
			}},
		})
	}))
	chs, err := c.ChapterInfosWeb(context.Background(), "b1")
	if err != nil {
		t.Fatal(err)
	}
	if len(chs) != 2 || chs[0].Title != "第一章" || chs[1].Paid != 1 {
		t.Fatalf("chapters = %+v", chs)
	}
}

// makeFrag encrypts plaintext the way the server does: leading 'P' (dropped
// by dT), shuffle positions applied to the base64 body, then the uppercase
// md5 prefix. The shuffle is intentionally identity here — decryptDT with a
// no-op position vector must still round-trip, which is what the golden test
// in webcrypto_test.go covers with real captured traffic.
// encryptDT is the inverse of decryptDT (for fixtures): forward pair-swap
// order over the base64 body, prefixed with the throwaway first byte 'P'.
func encryptDT(plain string) string {
	s := []byte(base64.StdEncoding.EncodeToString([]byte(plain)))
	pos := dtPositions(string(s))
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

// makeFrag wraps one slice of the combined ciphertext with the md5 prefix.
func makeFrag(ciphertext string) string {
	return strings.ToUpper(md5hex(ciphertext)) + ciphertext
}

func TestChapterTextWebEncryptedPipeline(t *testing.T) {
	// The server splits one continuous ciphertext stream across fragments.
	full := encryptDT("第一段\n\n第二段\n第三段")
	half := len(full) / 2
	frag0, frag1 := makeFrag(full[:half]), makeFrag(full[half:])
	c := newWebTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/web/book/info":
			json.NewEncoder(w).Encode(map[string]interface{}{
				"errCode": 0, "bookId": "b1", "format": "txt", "title": "t",
			})
		case r.URL.Path == "/web/book/chapter/t_0":
			io.WriteString(w, frag0)
		case r.URL.Path == "/web/book/chapter/t_1":
			io.WriteString(w, frag1)
		default:
			io.WriteString(w, "{}")
		}
	}))
	paras, err := c.ChapterTextWeb(context.Background(), "b1", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(paras) != 3 || paras[0] != "第一段" || paras[2] != "第三段" {
		t.Fatalf("paras = %v", paras)
	}
}

func TestChapterTextWebEmptyLocked(t *testing.T) {
	c := newWebTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/web/book/info" {
			json.NewEncoder(w).Encode(map[string]interface{}{
				"errCode": 0, "bookId": "b1", "format": "epub", "title": "t",
			})
			return
		}
		io.WriteString(w, "{}")
	}))
	paras, err := c.ChapterTextWeb(context.Background(), "b1", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(paras) != 0 {
		t.Fatalf("paras = %v, want empty", paras)
	}
}

func TestChapterContentParamsSignedShape(t *testing.T) {
	p := chapterContentParams("25802407", 53, 0, 1797435085, 90345025)
	if p["b"] != "832322d07189b6a783291eb" {
		t.Errorf("b = %q", p["b"])
	}
	if p["c"] != "d8232f00235d82c8d161fb2" {
		t.Errorf("c = %q", p["c"])
	}
	if p["ps"] == "" || p["pc"] == "" || p["s"] == "" {
		t.Errorf("missing signed fields: %+v", p)
	}
}

func TestShelfReadsSyncShape(t *testing.T) {
	c := newWebTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]interface{}{
			"errCode": 0,
			"books": []map[string]interface{}{
				{"bookId": "b1", "title": "书一", "author": "作者甲", "cover": "https://c1", "finished": 1},
				{"bookId": "b2"},
			},
			"bookProgress": []map[string]interface{}{
				{"bookId": "b1", "progress": 42, "chapterUid": 5},
			},
		})
	}))
	books, err := c.Shelf(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(books) != 2 || books[0].ReadProgress != 42 || books[1].ReadProgress != 0 {
		t.Fatalf("shelf = %+v", books)
	}
	if books[0].Title != "书一" || books[0].Author != "作者甲" || books[0].Finish != 1 {
		t.Fatalf("book meta = %+v", books[0])
	}
}
