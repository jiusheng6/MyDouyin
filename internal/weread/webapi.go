// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

package weread

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
)

// webPostRaw posts JSON and returns the body as a raw string — the chapter
// content endpoints answer either an encrypted string payload or a small
// JSON object ({} or {"errCode":…}), never a document worth unmarshalling
// wholesale.
func (c *Client) webPostRaw(ctx context.Context, path string, body interface{}) (string, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	u := c.webBase + path
	if err := c.waitHost(ctx, u); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", webUserAgent)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://weread.qq.com")
	if m, ok := body.(map[string]string); ok && m["b"] != "" {
		// b is already encodeE(bookId) — the reader hash used in page URLs.
		req.Header.Set("Referer", c.webBase+"/web/reader/"+m["b"])
	}
	if ck := c.session.WebCookies; ck != "" {
		req.Header.Set("Cookie", ck)
	}
	resp, err := c.webHTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if resp.StatusCode != http.StatusOK {
		return "", &httpStatusError{Status: resp.StatusCode, Body: string(data[:min(len(data), 200)])}
	}
	return string(data), nil
}

// webPost posts JSON to the web API with the imported cookie session.
func (c *Client) webPost(ctx context.Context, path string, body interface{}, out interface{}) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	u := c.webBase + path
	if err := c.waitHost(ctx, u); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", webUserAgent)
	req.Header.Set("Content-Type", "application/json")
	if ck := c.session.WebCookies; ck != "" {
		req.Header.Set("Cookie", ck)
	}
	resp, err := c.webHTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if resp.StatusCode != http.StatusOK {
		return &httpStatusError{Status: resp.StatusCode, Body: string(data[:min(len(data), 200)])}
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return err
		}
	}
	return nil
}

// webErrCode inspects the errCode convention shared across /web endpoints.
type webErrBody struct {
	ErrCode int    `json:"errCode"`
	ErrMsg  string `json:"errMsg"`
}

func (e webErrBody) err() error {
	if e.ErrCode == 0 {
		return nil
	}
	if e.ErrCode == -2012 || e.ErrCode == -2010 {
		return errNeedLogin
	}
	return &apiError{Code: e.ErrCode, Message: e.ErrMsg}
}

// cookieValue extracts one key from a raw cookie header fragment.
func cookieValue(header, key string) string {
	for _, part := range strings.Split(header, ";") {
		part = strings.TrimSpace(part)
		if strings.HasPrefix(part, key+"=") {
			return strings.TrimPrefix(part, key+"=")
		}
	}
	return ""
}

// errNeedLogin is returned when the web session is missing or expired.
var errNeedLogin = &apiError{Code: -2012, Message: "web session missing or expired"}

// WebUser is /web/user response (signed-in account info).
type WebUser struct {
	webErrBody
	VID      int    `json:"userVid"`
	Name     string `json:"name"`
	Avatar   string `json:"avatar"`
	IsPaying int    `json:"isPaying"`
}

// User fetches the signed-in account, validating the imported cookie.
// /web/user requires ?userVid matching the cookie's wr_vid.
func (c *Client) User(ctx context.Context) (*WebUser, error) {
	vid := cookieValue(c.session.WebCookies, "wr_vid")
	if vid == "" {
		return nil, errNeedLogin
	}
	var out WebUser
	q := url.Values{"userVid": {vid}}
	if err := c.webGet(ctx, "/web/user", q, &out); err != nil {
		return nil, err
	}
	if err := out.err(); err != nil {
		return nil, err
	}
	return &out, nil
}

// ShelfBook is one row of the reader's bookshelf.
type ShelfBook struct {
	BookID       string `json:"bookId"`
	Title        string `json:"title"`
	Author       string `json:"author"`
	Cover        string `json:"cover"`
	Finish       int    `json:"finish"`
	Format       string `json:"format"`
	ReadProgress int    `json:"readProgress"`
}

// Shelf fetches GET /web/shelf/sync or falls back to /web/shelf.
func (c *Client) Shelf(ctx context.Context) ([]ShelfBook, error) {
	var out struct {
		webErrBody
		Books []struct {
			BookID   string `json:"bookId"`
			Title    string `json:"title"`
			Author   string `json:"author"`
			Cover    string `json:"cover"`
			Format   string `json:"format"`
			Finished int    `json:"finished"`
		} `json:"books"`
		BookProgress []struct {
			BookID     string `json:"bookId"`
			Progress   int    `json:"progress"`
			ChapterUID int    `json:"chapterUid"`
		} `json:"bookProgress"`
	}
	q := url.Values{"synckey": {"0"}, "teenmode": {"0"}, "lm": {"0"}, "lecture": {"0"}}
	if err := c.webGet(ctx, "/web/shelf/sync", q, &out); err != nil {
		return nil, err
	}
	if err := out.err(); err != nil {
		return nil, err
	}
	prog := map[string]int{}
	for _, p := range out.BookProgress {
		prog[p.BookID] = p.Progress
	}
	books := make([]ShelfBook, 0, len(out.Books))
	for _, b := range out.Books {
		books = append(books, ShelfBook{
			BookID: b.BookID, Title: b.Title, Author: b.Author,
			Cover: b.Cover, Format: b.Format, Finish: b.Finished,
			ReadProgress: prog[b.BookID],
		})
	}
	return books, nil
}

// ChapterInfosWeb fetches POST /web/book/chapterInfos.
func (c *Client) ChapterInfosWeb(ctx context.Context, bookID string) ([]ChapterInfo, error) {
	var out struct {
		webErrBody
		Data []struct {
			BookID  string        `json:"bookId"`
			Updated []ChapterInfo `json:"updated"`
		} `json:"data"`
	}
	body := map[string]interface{}{
		"bookIds":  []string{bookID},
		"synckeys": []int{0},
		"teenmode": 0,
	}
	if err := c.webPost(ctx, "/web/book/chapterInfos", body, &out); err != nil {
		return nil, err
	}
	if err := out.err(); err != nil {
		return nil, err
	}
	for _, d := range out.Data {
		if d.BookID == bookID {
			return d.Updated, nil
		}
	}
	if len(out.Data) > 0 {
		return out.Data[0].Updated, nil
	}
	return nil, nil
}

// ChapterReadWeb is the decrypted payload of one chapter: epub books yield
// XHTML plus the publisher stylesheet, txt books yield plain text.
type ChapterReadWeb struct {
	HTML    string // epub: decrypted XHTML body; txt: empty
	Styles  string // epub: decrypted CSS; txt: empty
	Text    string // txt: decrypted plain text; epub: empty
	Empty   bool   // server answered {} for every fragment (locked/foreign chapter)
	ErrCode int    // first non-zero errCode seen in a fragment response
}

// fetchChapterFrag posts one fragment request to /web/book/chapter/{ep} and
// strips the md5 prefix. Empty or errored fragments return ("", errCode, nil).
func (c *Client) fetchChapterFrag(ctx context.Context, bookID string, chapterUID int, ep string, st, ct int64, r int) (string, int, error) {
	params := chapterContentParams(bookID, chapterUID, st, ct, r)
	raw, err := c.webPostRaw(ctx, "/web/book/chapter/"+ep, params)
	if err != nil {
		return "", 0, err
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "{}" {
		return "", 0, nil
	}
	if strings.HasPrefix(trimmed, "{") {
		var obj webErrBody
		if json.Unmarshal([]byte(trimmed), &obj) == nil && obj.ErrCode != 0 {
			if obj.ErrCode == -2012 || obj.ErrCode == -2010 {
				return "", obj.ErrCode, errNeedLogin
			}
			return "", obj.ErrCode, nil
		}
		return "", 0, fmt.Errorf("weread: unexpected fragment body %.80s", trimmed)
	}
	return chkStrip(trimmed), 0, nil
}

// ChapterReadEncrypted fetches and decrypts one chapter through the web
// reader pipeline (chapter/e_0..e_3 for epub, chapter/t_0..t_1 for txt).
func (c *Client) ChapterReadEncrypted(ctx context.Context, bookID string, chapterUID int, epub bool) (*ChapterReadWeb, error) {
	ct := c.now().Unix()
	out := &ChapterReadWeb{}
	rnd := func() int {
		n := secureRandInt(10000)
		return n * n
	}
	if epub {
		frags := make([]string, 4)
		errs := make([]error, 4)
		codes := make([]int, 4)
		type job struct {
			i  int
			ep string
			st int64
		}
		jobs := []job{{0, "e_0", 0}, {1, "e_1", 0}, {2, "e_2", 1}, {3, "e_3", 0}}
		var wg sync.WaitGroup
		for _, j := range jobs {
			wg.Add(1)
			go func(j job) {
				defer wg.Done()
				frags[j.i], codes[j.i], errs[j.i] = c.fetchChapterFrag(ctx, bookID, chapterUID, j.ep, j.st, ct, rnd())
			}(j)
		}
		wg.Wait()
		for _, err := range errs {
			if err != nil {
				return nil, err
			}
		}
		for _, code := range codes {
			if code != 0 {
				out.ErrCode = code
				return out, nil
			}
		}
		if frags[0] == "" && frags[1] == "" && frags[3] == "" {
			out.Empty = true
			return out, nil
		}
		styles, err := decryptDT(frags[2])
		if err != nil {
			return nil, err
		}
		html, err := decryptDT(frags[0] + frags[1] + frags[3])
		if err != nil {
			return nil, err
		}
		out.HTML, out.Styles = html, styles
		return out, nil
	}
	f0, code0, err := c.fetchChapterFrag(ctx, bookID, chapterUID, "t_0", 0, ct, rnd())
	if err != nil {
		return nil, err
	}
	f1, code1, err := c.fetchChapterFrag(ctx, bookID, chapterUID, "t_1", 0, ct, rnd())
	if err != nil {
		return nil, err
	}
	if code0 != 0 || code1 != 0 {
		out.ErrCode = code0 + code1
		return out, nil
	}
	if f0 == "" && f1 == "" {
		out.Empty = true
		return out, nil
	}
	text, err := decryptDT(f0 + f1)
	if err != nil {
		return nil, err
	}
	out.Text = text
	return out, nil
}

// ChapterTextWeb decrypts one chapter and flattens it to plain paragraphs:
// epub XHTML is tag-stripped per block element, txt content splits on lines.
func (c *Client) ChapterTextWeb(ctx context.Context, bookID string, chapterUID int) ([]string, error) {
	info, err := c.BookInfoWeb(ctx, bookID)
	if err != nil {
		return nil, err
	}
	epub := info.Format == "epub"
	read, err := c.ChapterReadEncrypted(ctx, bookID, chapterUID, epub)
	if err != nil {
		return nil, err
	}
	if read.Empty {
		return nil, nil
	}
	if read.ErrCode != 0 {
		return nil, &apiError{Code: read.ErrCode, Message: "chapter locked"}
	}
	if epub {
		return xhtmlParagraphs(read.HTML), nil
	}
	return splitParagraphs(read.Text), nil
}

// ReadProgressUpload posts the current reading position (POST /web/book/read).
func (c *Client) ReadProgressUpload(ctx context.Context, bookID string, chapterUID, chapterIdx, readingSeconds, progress int) error {
	var out webErrBody
	body := map[string]interface{}{
		"bookId":      bookID,
		"chapterUid":  chapterUID,
		"chapterIdx":  chapterIdx,
		"readingTime": readingSeconds,
		"progress":    progress,
		"appId":       "web",
		"ct":          c.now().Unix(),
		"pc":          "",
		"ps":          "",
		"ts":          c.now().UnixMilli(),
		"sig":         "",
		"rn":          secureRandInt(1000),
	}
	return c.webPost(ctx, "/web/book/read", body, &out)
}

func splitParagraphs(s string) []string {
	var out []string
	for _, p := range bytesSplit(s) {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func bytesSplit(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

var _ = strconv.Itoa
