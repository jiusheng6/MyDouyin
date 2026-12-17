// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

package weread

import (
	"context"
	"net/url"
	"strconv"
)

// Search calls GET /book/search via the app API (works with guest session).
func (c *Client) Search(ctx context.Context, keyword string, count, offset int) ([]SearchBook, error) {
	q := url.Values{
		"keyword": {keyword},
		"maxIdx":  {strconv.Itoa(offset)},
		"count":   {strconv.Itoa(count)},
	}
	var out struct {
		Books []struct {
			BookInfo
			ReadingCount int `json:"readingCount"`
		} `json:"books"`
		TotalCount int `json:"totalCount"`
	}
	if err := c.appGet(ctx, "/book/search", q, &out); err != nil {
		return nil, err
	}
	books := make([]SearchBook, 0, len(out.Books))
	for _, b := range out.Books {
		books = append(books, SearchBook{BookInfo: b.BookInfo, ReadingCount: b.ReadingCount})
	}
	return books, nil
}

// BookInfo calls GET /book/info (app API).
func (c *Client) BookInfo(ctx context.Context, bookID string) (*BookInfo, error) {
	q := url.Values{"bookId": {bookID}}
	var out BookInfo
	if err := c.appGet(ctx, "/book/info", q, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ChapterInfos calls GET /book/chapterInfos (app API).
func (c *Client) ChapterInfos(ctx context.Context, bookIDs []string) (map[string][]ChapterInfo, error) {
	q := url.Values{"bookIds": {joinStr(bookIDs, ",")}, "synckeys": {"0"}}
	var out struct {
		Data []struct {
			BookID  string        `json:"bookId"`
			Updated []ChapterInfo `json:"updated"`
		} `json:"data"`
	}
	if err := c.appGet(ctx, "/book/chapterInfos", q, &out); err != nil {
		return nil, err
	}
	m := make(map[string][]ChapterInfo, len(out.Data))
	for _, d := range out.Data {
		m[d.BookID] = d.Updated
	}
	return m, nil
}

// DownloadChapter fetches one EPUB fragment through /book/download?chapterUid=.
// Returns the raw (still AES-encrypted) payload for keys derived via
// ChapterKey; callers decrypt with DecryptChapter.
func (c *Client) DownloadChapter(ctx context.Context, bookID string, chapterUID int) ([]byte, error) {
	q := url.Values{"bookId": {bookID}, "chapterUid": {strconv.Itoa(chapterUID)}}
	var raw []byte
	u := c.apiBase + "/book/download?" + q.Encode()
	if err := c.waitHost(ctx, u); err != nil {
		return nil, err
	}
	req, err := newReq(ctx, u)
	if err != nil {
		return nil, err
	}
	c.appHeaders(req)
	return fetchRaw(c.http, req, &raw)
}

// SearchWeb calls the web search (anonymous).
func (c *Client) SearchWeb(ctx context.Context, keyword string, count, offset int) ([]SearchBook, error) {
	q := url.Values{
		"query": {keyword}, "maxIdx": {strconv.Itoa(offset)},
		"fragmentSize": {"120"}, "count": {strconv.Itoa(count)},
	}
	var out struct {
		Books []struct {
			BookInfo
		} `json:"books"`
	}
	if err := c.webGet(ctx, "/web/search/global", q, &out); err != nil {
		return nil, err
	}
	books := make([]SearchBook, 0, len(out.Books))
	for _, b := range out.Books {
		books = append(books, SearchBook{BookInfo: b.BookInfo})
	}
	return books, nil
}

// BookInfoWeb calls /web/book/info (requires imported cookie), cached per
// bookId for the lifetime of the client — format/intro do not change.
func (c *Client) BookInfoWeb(ctx context.Context, bookID string) (*BookInfo, error) {
	c.mu.Lock()
	if c.infoCache != nil {
		if hit, ok := c.infoCache[bookID]; ok {
			c.mu.Unlock()
			return hit, nil
		}
	}
	c.mu.Unlock()
	q := url.Values{"bookId": {bookID}}
	var out struct {
		BookInfo
		ErrCode int    `json:"errCode"`
		ErrMsg  string `json:"errMsg"`
	}
	if err := c.webGet(ctx, "/web/book/info", q, &out); err != nil {
		return nil, err
	}
	if out.ErrCode != 0 {
		return nil, &apiError{Code: out.ErrCode, Message: out.ErrMsg}
	}
	c.mu.Lock()
	if c.infoCache == nil {
		c.infoCache = map[string]*BookInfo{}
	}
	c.infoCache[bookID] = &out.BookInfo
	c.mu.Unlock()
	return &out.BookInfo, nil
}

func joinStr(parts []string, sep string) string {
	if len(parts) == 0 {
		return ""
	}
	out := parts[0]
	for _, p := range parts[1:] {
		out += sep + p
	}
	return out
}
