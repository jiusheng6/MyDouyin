package webclient

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"douyin/internal/core"
)

const logPath = "/api/v1/diagnostics/requests"

func TestRequestLogAccess(t *testing.T) {
	h := New(core.Info{}, pairPassword)
	cookie := checkCookie(t, gatewayRequest(h, "/login", `{"password":"`+pairPassword+`"}`, nil), lifetime)
	read := func(handler http.Handler, login *http.Cookie, method string, header http.Header, want int) {
		t.Helper()
		r := httptest.NewRequest(method, "https://gateway.test"+logPath, nil)
		for k, values := range header {
			r.Header[k] = values
		}
		if login != nil {
			r.AddCookie(login)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
			t.Errorf("%s status %d, want %d and no-store", method, w.Code, want)
		}
		if want == 200 && !strings.Contains(w.Body.String(), `"items":[]`) {
			t.Error("reading the log must not itself create entries")
		}
	}
	read(New(core.Info{}, ""), nil, "GET", nil, 403)
	read(h, nil, "GET", nil, 401)
	read(h, cookie, "GET", nil, 200)
	read(h, cookie, "GET", http.Header{"Sec-Fetch-Site": {"same-origin"}, "Origin": {"https://gateway.test"}}, 200)
	read(h, cookie, "GET", http.Header{"Origin": {"https://elsewhere.test"}}, 403)
	read(h, cookie, "GET", http.Header{"Origin": {"http://gateway.test"}}, 403)
	read(h, cookie, "GET", http.Header{"Origin": {"https://gateway.test", "https://elsewhere.test"}}, 403)
	read(h, cookie, "GET", http.Header{"Sec-Fetch-Site": {"cross-site"}}, 403)
	read(h, cookie, "GET", http.Header{"Sec-Fetch-Site": {"same-site"}}, 403)
	read(h, cookie, "POST", nil, 405)
	read(h, cookie, "DELETE", nil, 405)
	gatewayRequest(h, "/logout", "", cookie)
	read(h, cookie, "GET", nil, 401)
}

func TestRequestLogProxy(t *testing.T) {
	const failed = `{"error":{"code":"tiktok_empty_response","message":"private-message（HTTP 200，页面就绪未确认，已观察到签名参数）","verify":{"url":"private-url"}}}`
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Query().Get("channel") {
		case "following_users":
			w.WriteHeader(502)
			w.Write([]byte(failed))
		case "following":
			w.WriteHeader(403)
			w.Write([]byte(`{"error":{"code":"private-code","message":"private-raw"}}`))
		default:
			w.Write([]byte(`{"id":"private-id","text":"private-text"}`))
		}
	}))
	defer api.Close()
	info := core.Info{APIBaseURL: api.URL, MediaBaseURL: api.URL, Token: "private-bearer"}
	dir := t.TempDir()
	h, err := NewPersistent(info, pairPassword, dir)
	if err != nil {
		t.Fatal(err)
	}
	cookie := checkCookie(t, gatewayRequest(h, "/login", `{"password":"`+pairPassword+`"}`, nil), lifetime)
	get := func(path string, want int) string {
		t.Helper()
		r := httptest.NewRequest("GET", "https://gateway.test"+path, nil)
		r.AddCookie(cookie)
		r.Header.Set("User-Agent", "private-agent")
		r.Header.Set("X-Forwarded-For", "198.51.100.10")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("got %d, want %d", w.Code, want)
		}
		return w.Body.String()
	}
	get("/api/v1/modes/tiktok/comments?id=private-id&replyId=private-reply", 200)
	get("/api/v1/modes/tiktok/feed?channel=following", 403)
	if got := get("/api/v1/modes/tiktok/feed?channel=following_users&cursor=private-cursor", 502); got != failed {
		t.Fatal("diagnostics changed the response")
	}
	get("/api/v1/auth/status", 200)
	get("/api/v1/douyin/dms/private-thread", 200)
	get("/api/v1/modes/private-mode/detail", 200)
	get("/api/v1/modes/tiktok/comments/private-path", 200)
	get("/media/private-media", 200)
	gatewayRequest(h, "/api/v1/modes/tiktok/comments", "private-comment", cookie)
	result := get(logPath, 200)
	for _, forbidden := range []string{"private-", cookie.Value, pairPassword, "198.51.100.10", "gateway.test", "/api/"} {
		if strings.Contains(result, forbidden) {
			t.Fatal("request log included private or unclassified data")
		}
	}
	var log struct {
		Capacity int
		Items    []requestEntry
	}
	if json.Unmarshal([]byte(result), &log) != nil || log.Capacity != 100 || len(log.Items) != 3 {
		t.Fatal("unexpected log envelope or count")
	}
	first, second, third := log.Items[0], log.Items[1], log.Items[2]
	if first.Route != "tiktok.following_users" || first.Status != 502 || first.Code != "tiktok_empty_response" ||
		first.UpstreamStatus != 200 || first.PageReady == nil || *first.PageReady || first.SignatureSeen == nil || !*first.SignatureSeen ||
		first.Time.IsZero() || first.Method != "GET" || first.DurationMS < 0 ||
		second.Route != "tiktok.following" || second.Status != 403 || second.Code != "" ||
		third.Route != "tiktok.replies" || third.Status != 200 {
		t.Fatal("missing or misclassified diagnostics")
	}
	// A restart keeps the session but discards all diagnostics.
	h, err = NewPersistent(info, pairPassword, dir)
	if err != nil || !strings.Contains(get(logPath, 200), `"items":[]`) {
		t.Fatal("request log persisted across restart")
	}
}

func TestRequestLogBounds(t *testing.T) {
	var log requestLog
	for i := range 105 {
		log.append(requestEntry{DurationMS: int64(i)})
	}
	snapshot := log.snapshot()
	if len(snapshot) != 100 {
		t.Fatal("unbounded history")
	}
	var group sync.WaitGroup
	for range 4 {
		group.Go(func() {
			for range 200 {
				log.append(requestEntry{Time: time.Now()})
				_ = log.snapshot()
			}
		})
	}
	group.Wait()
	for i, e := range snapshot {
		if e.DurationMS != int64(104-i) {
			t.Fatal("ring did not return a stable newest-first snapshot")
		}
	}
}

func TestRequestLogCategories(t *testing.T) {
	for path, want := range map[string]string{
		"tiktok/feed":                           "tiktok.foryou",
		"tiktok/feed?channel=author:private-id": "tiktok.author",
		"tiktok/feed?channel=private-channel":   "tiktok.feed",
		"tiktok/comments?id=private-id":         "tiktok.comments",
		"live/feed?channel=adult_pandalive":     "pandalive.feed",
		"live/feed?channel=following_pandalive": "pandalive.following",
		"youtube/detail?id=private-id":          "youtube.detail",
		"douyin/comments?id=private-id":         "douyin.comments",
		"tiktok/comments%2Fprivate-path":        "",
		"tiktok%2Fcomments":                     "",
	} {
		r := httptest.NewRequest("GET", "/api/v1/modes/"+path, nil)
		if got := requestRoute(r); got != want {
			t.Errorf("got category %q, want %q", got, want)
		}
	}
	e := requestEntry{Route: "tiktok.comments"}
	e.classifyError([]byte(`{"error":{"code":"tiktok_rate_limited","message":"（HTTP 429，未观察到签名参数）"}}`))
	if e.UpstreamStatus != 429 || e.PageReady != nil || e.SignatureSeen == nil || *e.SignatureSeen {
		t.Fatal("unknown page readiness and absent signature must remain distinct")
	}
	for _, data := range []string{
		`{"error":{"code":"unknown","message":"（HTTP 429，已观察到签名参数）"}}`,
		`{"error":{"code":"tiktok_verification","message":"` + strings.Repeat("x", 8<<10) + `"}}`,
		`{"error":{"code":"upstream",`,
	} {
		e := requestEntry{Route: "tiktok.comments"}
		e.classifyError([]byte(data))
		if e.Code != "" || e.UpstreamStatus != 0 || e.PageReady != nil || e.SignatureSeen != nil {
			t.Fatal("accepted unknown, oversized or malformed error")
		}
	}
}

func TestRequestLogReasons(t *testing.T) {
	for _, tc := range []struct{ suffix, reason string }{
		{"尚未核实当前账号，未读取官网名单。请在账号页点「重新检查」。", "account_unverified"},
		{"已核对官网账号，但页面没有显示可读取的已关注名单。", "list_missing"},
		{"官网账号与授权账号不一致，未使用页面中的名单。", "account_mismatch"},
		{"官网账号与授权账号不一致，未使用页面中的名单。private-data", ""},
	} {
		e := requestEntry{Route: "tiktok.following_users"}
		e.classifyError([]byte(`{"error":{"code":"tiktok_empty_response","message":"private-message（HTTP 200，页面已就绪，未观察到签名参数） ` + tc.suffix + `"}}`))
		if e.Code != "tiktok_empty_response" || e.Reason != tc.reason || e.UpstreamStatus != 200 ||
			e.PageReady == nil || !*e.PageReady || e.SignatureSeen == nil || *e.SignatureSeen {
			t.Errorf("missing observations or unexpected reason for %q", tc.reason)
		}
		data, err := json.Marshal(e)
		if err != nil || strings.Contains(string(data), "private") || strings.Contains(string(data), tc.suffix) {
			t.Error("raw message leaked into diagnostics")
		}
	}
	for route, want := range map[string]string{"tiktok.following_users": "tiktok_browser_login", "douyin.comments": ""} {
		e := requestEntry{Route: route}
		e.classifyError([]byte(`{"error":{"code":"tiktok_browser_login","message":"private-message"}}`))
		if e.Code != want || e.Reason != "" {
			t.Errorf("wrong login classification for %s", route)
		}
	}
}

func TestRequestLogItems(t *testing.T) {
	for _, tc := range []struct {
		route, body string
		want        int // -1 means no count available.
	}{
		{"tiktok.following", `{"shelves":[{"items":[{}]}],"items":[{"comments":[{},{}]},{"title":"private"}]}`, 2},
		{"tiktok.comments", `{"comments":[],"total":5}`, 0},
		{"tiktok.replies", `{"items":[{"text":"private"}],"total":100}`, 1},
		{"tiktok.comments", `{"items":null}`, -1},
		{"tiktok.following", `{"nested":{"items":[{}]}}`, -1},
		{"tiktok.detail", `{"items":[{}]}`, -1},
		{"tiktok.feed", `{"items":[{},`, -1},
		{"tiktok.feed", `{"items":["` + strings.Repeat("x", 1<<20) + `"]}`, -1},
	} {
		e := requestEntry{Route: tc.route}
		e.countItems([]byte(tc.body))
		if tc.want == -1 && e.ItemCount != nil || tc.want >= 0 && (e.ItemCount == nil || *e.ItemCount != tc.want) {
			t.Errorf("wrong count for %s, want %d", tc.route, tc.want)
		}
	}
}
