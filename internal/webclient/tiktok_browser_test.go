package webclient

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"douyin/internal/core"
	"douyin/internal/tiktok"
)

func TestGatewayTikTokVerification(t *testing.T) {
	const path = "/api/v1/auth/tiktok/browser"
	const start = `{"action":"start"}`
	var owners []string
	var fail error
	h, err := NewPersistentWithTikTok(core.Info{}, pairPassword, t.TempDir(), func(ctx context.Context, owner string, cmd tiktok.VerifyRequest) (tiktok.VerifyView, error) {
		owners = append(owners, owner)
		return tiktok.VerifyView{State: "waiting"}, fail
	})
	if err != nil {
		t.Fatal(err)
	}
	login := func() *http.Cookie {
		return checkCookie(t, gatewayRequest(h, "/login", `{"password":"`+pairPassword+`"}`, nil), lifetime)
	}
	a, b := login(), login()
	if w := gatewayRequest(h, path, start, nil); w.Code != 401 {
		t.Fatalf("anonymous: %d", w.Code)
	}
	for _, change := range []func(*http.Request){
		func(r *http.Request) { r.Method = "GET" },
		func(r *http.Request) { r.TLS = nil },
		func(r *http.Request) { r.Header.Del("Origin") },
		func(r *http.Request) { r.Header.Set("Origin", "https://gateway.test.invalid") },
		func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") },
		func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") },
		func(r *http.Request) { r.URL.RawQuery = "action=start" },
	} {
		r := httptest.NewRequest("POST", "https://gateway.test"+path, strings.NewReader(start))
		r.Header.Set("Origin", "https://gateway.test")
		r.Header.Set("Content-Type", "application/json")
		r.AddCookie(a)
		change(r)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code < 400 {
			t.Errorf("accepted bad origin, method or header")
		}
	}
	gesture := `{"action":"gesture","lease":"` + strings.Repeat("a", 64) + `","frame":"` + strings.Repeat("b", 32) + `","points":[`
	for _, body := range []string{
		start + start, start + strings.Repeat(" ", 8192), `{"action":"start","url":"https://example.org"}`,
		`{"action":"click"}`, gesture + `{"x":1}]}`, gesture + `{"x":0,"y":null}]}`,
		gesture + `{"x":0,"y":1,"target":"body"}]}`, gesture + `{"x":1.1,"y":1}]}`,
	} {
		if w := gatewayRequest(h, path, body, a); w.Code < 400 {
			t.Error("accepted malformed operation")
		}
	}
	if len(owners) != 0 {
		t.Fatal("untrusted request reached browser")
	}
	for _, cookie := range []*http.Cookie{a, a, b} {
		w := gatewayRequest(h, path, start, cookie)
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"waiting"`) || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
			t.Fatalf("authenticated view: %d", w.Code)
		}
	}
	if len(owners) != 3 || owners[0] == "" || owners[0] != owners[1] || owners[1] == owners[2] || owners[0] == a.Value {
		t.Fatal("browser lease not isolated by login")
	}
	for failure, status := range map[error]int{
		tiktok.ErrVerificationBusy: 409, tiktok.ErrVerificationExpired: 410, tiktok.ErrNeedLogin: 401,
		errors.New("private fixture error"): 503,
	} {
		fail = failure
		w := gatewayRequest(h, path, gesture+`{"x":0.25,"y":0.75}]}`, a)
		if w.Code != status || strings.Contains(w.Body.String(), "private fixture") || strings.Contains(w.Body.String(), owners[0]) {
			t.Errorf("error mapping %d, want %d", w.Code, status)
		}
	}
}
