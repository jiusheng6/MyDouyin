package webclient

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// One ephemeral ring per protected gateway. A snapshot is shared by all
// authenticated devices, so retain only these fixed categories and measurements.
type requestLog struct {
	mu    sync.Mutex
	items [100]requestEntry
	next  int
	size  int
}

type requestEntry struct {
	Time           time.Time `json:"time"`
	Method         string    `json:"method"`
	Route          string    `json:"route"`
	Status         int       `json:"status"`
	DurationMS     int64     `json:"durationMs"`
	ItemCount      *int      `json:"itemCount,omitempty"`
	Code           string    `json:"code,omitempty"`
	Reason         string    `json:"reason,omitempty"`
	UpstreamStatus int       `json:"upstreamStatus,omitempty"`
	PageReady      *bool     `json:"pageReady,omitempty"`
	SignatureSeen  *bool     `json:"signatureSeen,omitempty"`
}

func (l *requestLog) append(e requestEntry) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.items[l.next] = e
	l.next = (l.next + 1) % len(l.items)
	l.size = min(l.size+1, len(l.items))
}

func (l *requestLog) snapshot() []requestEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	items := make([]requestEntry, l.size)
	for i := range items {
		items[i] = l.items[(l.next-1-i+len(l.items))%len(l.items)]
	}
	return items
}

// The outer gateway has checked the session. Same-origin GETs often omit
// Origin, but never accept cross-site browser requests or conflicting origins.
func (l *requestLog) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "仅支持 GET 请求", http.StatusMethodNotAllowed)
		return
	}
	site, origins := r.Header.Values("Sec-Fetch-Site"), r.Header.Values("Origin")
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	if l == nil || len(site) > 1 || len(site) == 1 && site[0] != "same-origin" ||
		len(origins) > 1 || len(origins) == 1 && !strings.EqualFold(origins[0], scheme+"://"+r.Host) {
		http.Error(w, "请在已登录的本站页面查看请求日志", http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, no-store")
	_ = json.NewEncoder(w).Encode(map[string]any{"items": l.snapshot(), "capacity": len(l.items)})
}

type requestLogKey struct{}

type requestStatusWriter struct {
	http.ResponseWriter
	status int
}

func (w *requestStatusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *requestStatusWriter) WriteHeader(status int) {
	if status >= 200 && w.status == 0 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (l *requestLog) observe(next http.Handler) http.Handler {
	if l == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		route := requestRoute(r)
		if route == "" {
			next.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		e := requestEntry{Method: http.MethodGet, Route: route}
		rw := &requestStatusWriter{ResponseWriter: w}
		next.ServeHTTP(rw, r.WithContext(context.WithValue(r.Context(), requestLogKey{}, &e)))
		end := time.Now()
		e.Time = end.UTC().Truncate(time.Millisecond)
		e.DurationMS = end.Sub(start).Milliseconds()
		e.Status = rw.status
		if e.Status == 0 {
			e.Status = http.StatusOK
		}
		l.append(e)
	})
}

// Neither request paths nor query values are log fields. In particular, skip
// authentication, messages, uploads, media, writes and the log viewer itself.
func requestRoute(r *http.Request) string {
	if r.Method != http.MethodGet {
		return ""
	}
	path, ok := strings.CutPrefix(r.URL.EscapedPath(), "/api/v1/modes/")
	if !ok {
		return ""
	}
	mode, op, _ := strings.Cut(path, "/")
	switch mode {
	case "tiktok", "youtube", "douyin", "live":
	default:
		return ""
	}
	switch op {
	case "feed":
		channel := r.URL.Query().Get("channel")
		switch mode {
		case "tiktok":
			switch channel {
			case "", "foryou":
				return "tiktok.foryou"
			case "following_users", "following", "live":
				return "tiktok." + channel
			}
			if strings.HasPrefix(channel, "author:") {
				return "tiktok.author"
			}
		case "live":
			switch channel {
			case "following_pandalive":
				return "pandalive.following"
			case "pandalive", "rec_pandalive", "adult_pandalive":
				return "pandalive.feed"
			}
		}
	case "comments":
		if strings.TrimSpace(r.URL.Query().Get("replyId")) != "" {
			return mode + ".replies"
		}
	case "detail":
	default:
		return ""
	}
	return mode + "." + op
}

// Only scan bounded list responses already buffered by the proxy. Skip nested
// values without building cards, decoding comment bodies or retaining slices.
func (e *requestEntry) countItems(body []byte) {
	if len(body) > 1<<20 || strings.HasSuffix(e.Route, ".detail") {
		return
	}
	d := jsontext.NewDecoder(bytes.NewBuffer(body))
	if t, err := d.ReadToken(); err != nil || t.Kind() != jsontext.KindBeginObject {
		return
	}
	for d.PeekKind() == jsontext.KindString {
		key, err := d.ReadToken()
		if err != nil {
			return
		}
		if (key.String() == "items" || key.String() == "comments") && d.PeekKind() == jsontext.KindBeginArray {
			if _, err := d.ReadToken(); err != nil {
				return
			}
			n := 0
			for d.PeekKind() != jsontext.KindEndArray {
				if d.SkipValue() != nil {
					return
				}
				n++
			}
			e.ItemCount = &n
			return
		}
		if d.SkipValue() != nil {
			return
		}
	}
}

// The following-page fallback adds a fixed sentence after ttBrowserError's
// observations. Only the enum is retained, never the original message.
var followingReasons = map[string]string{
	"尚未核实当前账号，未读取官网名单。请在账号页点「重新检查」。": "account_unverified",
	"服务器浏览器未能打开官网关注页。":               "page_unavailable",
	"未能确认服务器会话。":                     "session_unconfirmed",
	"官网会话发生变化，未使用页面中的名单。":            "session_changed",
	"未识别官网关注页的内容。":                   "page_unrecognized",
	"官网关注页未显示可核对的账号信息。":              "account_hidden",
	"官网账号与授权账号不一致，未使用页面中的名单。":        "account_mismatch",
	"未能确认官网和服务器使用同一账号。":              "account_unconfirmed",
	"已核对官网账号，但页面没有显示可读取的已关注名单。":      "list_missing",
}

var tiktokObservations = regexp.MustCompile(`（HTTP ([1-5][0-9]{2})，(?:(页面已就绪|页面就绪未确认)，)?(已|未)观察到签名参数）$`)

func (e *requestEntry) classifyError(body []byte) {
	// Inspect only the small JSON error documents the proxy has already read.
	var envelope struct {
		Error struct{ Code, Message string }
	}
	if len(body) > 8<<10 || json.Unmarshal(body, &envelope) != nil {
		return
	}
	switch code := envelope.Error.Code; code {
	case "bad_request", "not_found", "unsupported", "need_login", "need_proxy", "need_companion", "need_verify", "upstream", "timeout":
		e.Code = code
	case "tiktok_browser", "tiktok_browser_login", "tiktok_empty_response", "tiktok_html_response", "tiktok_verification", "tiktok_verifying", "tiktok_rate_limited":
		if !strings.HasPrefix(e.Route, "tiktok.") {
			return
		}
		e.Code = code
		message := envelope.Error.Message
		var reason string
		if e.Route == "tiktok.following_users" && code == "tiktok_empty_response" {
			if before, suffix, ok := strings.Cut(message, "） "); ok {
				message = before + "）"
				reason = followingReasons[suffix]
			}
		}
		if m := tiktokObservations.FindStringSubmatch(message); m != nil {
			e.Reason = reason
			e.UpstreamStatus, _ = strconv.Atoi(m[1])
			if m[2] != "" {
				e.PageReady = new(m[2] == "页面已就绪")
			}
			e.SignatureSeen = new(m[3] == "已")
		}
	}
}
