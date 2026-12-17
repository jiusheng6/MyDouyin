// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

// Package weread implements the pure-Go backend for WeChat Reading (微信读书):
// anonymous device registration against the app API (i.weread.qq.com), book
// search/detail/chapter download, EPUB chapter decryption, and an optional
// web-session (wr_vid/wr_skey cookie) path for logged-in content.
package weread

import (
	"errors"
	"time"
)

const (
	// DefaultCacheLimitMB is the default bounded disk cache size in MiB.
	DefaultCacheLimitMB = 100

	// DefaultQPS and DefaultBurst configure the per-host outbound rate limiter.
	DefaultQPS   = 1.5
	DefaultBurst = 2

	defaultAPIBase  = "https://i.weread.qq.com"
	defaultWebBase  = "https://weread.qq.com"
	defaultAppVer   = "10.2.2"
	defaultBaseVer  = "10.2.2"
	defaultChannel  = "4"
	defaultOSVer    = "34"
	defaultUserAgent = "WeRead/10.2.2 WRBrand/xiaomi Android WeRead"
	webUserAgent    = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

	// builtinGuestToken is the app-bundled default from FeatureGuestTokenWrapper.
	// The server may override it through GET /feature; the client refreshes it.
	builtinGuestToken = "5ecdcfd7f"
)

// errRisk is returned when the app API rejects a request with the -2041
// risk-control code (signature accepted format-wise but gated, usually a
// TCaptcha wr_ticket requirement).
var errRisk = errors.New("weread: risk control rejected request (errcode -2041)")

// LoginInfo mirrors the /guestLogin and /login response body.
type LoginInfo struct {
	VID          int    `json:"vid"`
	AccessToken  string `json:"accessToken"`
	RefreshToken string `json:"refreshToken"`
	Name         string `json:"name"`
	Icon         string `json:"icon"`
}

// BookInfo mirrors GET /book/info fields used by MyDouyin.
type BookInfo struct {
	BookID      string `json:"bookId"`
	Title       string `json:"title"`
	Author      string `json:"author"`
	Cover       string `json:"cover"`
	Intro       string `json:"intro"`
	Publisher   string `json:"publisher"`
	Category    string `json:"category"`
	Price       float64 `json:"price"`
	Format      string `json:"format"`
	TotalWords  int    `json:"totalWords"`
	Rating      float64 `json:"rating"`
	ISBN        string `json:"isbn"`
	Finish      int    `json:"finish"`       // 1=完结
	Paid        int    `json:"paid"`         // 1=付费
	Type        int    `json:"type"`         // 0=出版/网文 epub, 3=txt?, 4=音频?
	ChapterSize int    `json:"chapterSize"`
}

// SearchBook is a /book/search result row.
type SearchBook struct {
	BookInfo
	ReadingCount int `json:"readingCount"`
}

// ChapterInfo mirrors one entry of /book/chapterInfos.
type ChapterInfo struct {
	ChapterUID int    `json:"chapterUid"`
	ChapterIdx int    `json:"chapterIdx"`
	Title      string `json:"title"`
	Level      int    `json:"level"`      // 目录层级
	Paid       int    `json:"paid"`
	Price      int    `json:"price"`
	WordCount  int    `json:"wordCount"`
}

// FeatureConfig mirrors GET /feature.
type FeatureConfig struct {
	Synckey int64                  `json:"synckey"`
	Feature map[string]interface{} `json:"feature"`
}

// apiError captures a non-zero errcode from the app API.
type apiError struct {
	Code    int
	ErrLog  string
	Message string
}

func (e *apiError) Error() string {
	if e.Message != "" {
		return "weread api: " + e.Message
	}
	return "weread api: errcode"
}

// httpStatusError preserves the upstream status for callers that special-case it.
type httpStatusError struct {
	Status int
	Body   string
}

func (e *httpStatusError) Error() string { return e.Body }

func isHTTPStatus(err error, codes ...int) bool {
	var he *httpStatusError
	if !errors.As(err, &he) {
		return false
	}
	for _, c := range codes {
		if he.Status == c {
			return true
		}
	}
	return false
}

var now = time.Now // test hook
