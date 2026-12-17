package plugin

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"
)

// HanimePageMaxBytes bounds the HTML passed from the desktop view to the plugin.
const HanimePageMaxBytes = 8 << 20

// A desktop session can load the bundle's HTML inside the original browser.
// No script-supplied headers or browser credentials cross this interface.
type hanimePageReader interface {
	HanimePage(context.Context, *url.URL) (int, string, error)
}

// HanimePageAllowed restricts the desktop view to the read-only endpoints
// used by the bundle. The media transport has a separate, wider host list.
func HanimePageAllowed(u *url.URL) bool {
	if u == nil || u.Scheme != "https" || u.Host != "hanime1.me" || u.User != nil ||
		u.Opaque != "" || u.RawPath != "" || u.Fragment != "" || u.ForceQuery || len(u.RawQuery) > 8192 {
		return false
	}
	if u.Path == "/" {
		return u.RawQuery == ""
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return false
	}
	positive := func(key string) bool {
		s := q.Get(key)
		if len(q[key]) != 1 || len(s) == 0 || len(s) > 15 || s[0] == '0' {
			return false
		}
		_, err := strconv.ParseUint(s, 10, 64)
		return err == nil
	}
	switch u.Path {
	case "/watch":
		return len(q) == 1 && positive("v")
	case "/loadComment":
		return positive("id") && len(q["type"]) == 1 && q.Get("type") == "video" &&
			(len(q) == 2 || len(q) == 3 && positive("offset"))
	case "/loadReplies":
		return len(q) == 1 && positive("id")
	case "/search":
		if !positive("page") {
			return false
		}
		for key, vals := range q {
			if len(vals) != 1 || !utf8.ValidString(vals[0]) || strings.ContainsAny(vals[0], "\x00\r\n") {
				return false
			}
			switch key {
			case "page", "query":
			case "genre", "sort":
				if len(vals[0]) == 0 || len(vals[0]) > 96 {
					return false
				}
			default:
				return false
			}
		}
		return true
	default:
		return false
	}
}

// HanimeCommentURL identifies JSON responses after strict page validation.
func HanimeCommentURL(u *url.URL) bool {
	return u != nil && (u.Path == "/loadComment" || u.Path == "/loadReplies")
}

func (w *webBinding) hanimePageResponse(req *http.Request, reader hanimePageReader) (*http.Response, error) {
	if req.Body != nil {
		req.Body.Close()
	}
	if req.Method != http.MethodGet || req.Body != nil && req.Body != http.NoBody ||
		!HanimePageAllowed(req.URL) || req.URL.Host != w.origin || req.Host != "" && req.Host != w.origin {
		return nil, errors.New("HAnime1 页面请求不受支持")
	}
	if err := w.ctx.Err(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(req.Context())
	defer cancel()
	stop := context.AfterFunc(w.ctx, cancel)
	defer stop()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	u := *req.URL
	status, html, err := reader.HanimePage(ctx, &u)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := w.ctx.Err(); err != nil {
		return nil, err
	}
	// Only return final responses. A redirect must never trigger a second
	// request through another transport, including after a session change.
	if status < 200 || status >= 300 && status < 400 || status >= 600 || len(html) > HanimePageMaxBytes {
		return nil, errors.New("HAnime1 页面响应异常")
	}
	contentType := "text/html; charset=utf-8"
	if HanimeCommentURL(req.URL) {
		contentType = "application/json; charset=utf-8"
	}
	return &http.Response{
		Request:       req,
		Status:        strconv.Itoa(status) + " " + http.StatusText(status),
		StatusCode:    status,
		Header:        http.Header{"Content-Type": {contentType}},
		ContentLength: int64(len(html)),
		Body:          io.NopCloser(strings.NewReader(html)),
	}, nil
}
