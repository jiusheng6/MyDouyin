package webclient

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"douyin/internal/core"
)

const pairPassword = "artificial-test-password"

func gatewayForTest(t *testing.T, data, password string) http.Handler {
	t.Helper()
	h, err := NewPersistent(core.Info{}, password, data)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func pairCode(t *testing.T, data string) string {
	t.Helper()
	code, err := GeneratePairCode(data, pairPassword)
	if err != nil || !regexp.MustCompile(`^[A-Z2-7]{16}$`).MatchString(code) {
		t.Fatal("invalid code", err)
	}
	return code
}

func gatewayRequest(h http.Handler, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
	method := "POST"
	if path == "/session" || path == "/" || strings.HasPrefix(path, "/.web-") {
		method = "GET"
	}
	r := httptest.NewRequest(method, "https://gateway.test"+path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", "https://gateway.test")
	if cookie != nil {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func checkCookie(t *testing.T, w *httptest.ResponseRecorder, ttl time.Duration) *http.Cookie {
	t.Helper()
	cookies := w.Result().Cookies()
	if w.Code != 204 || len(cookies) != 1 || w.Body.Len() != 0 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected login response %d", w.Code)
	}
	c := cookies[0]
	if c.Name != cookieName || c.Value == "" || c.Domain != "" || c.Path != "/" || c.MaxAge != int(ttl.Seconds()) ||
		!c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode {
		t.Fatal("unexpected cookie attributes")
	}
	return c
}

func TestPersistentGateway(t *testing.T) {
	data := t.TempDir()
	h := gatewayForTest(t, data, pairPassword)
	page := gatewayRequest(h, "/", "", nil)
	if !strings.Contains(page.Body.String(), `type="password"`) {
		t.Fatalf("incomplete login page %d bytes", page.Body.Len())
	}
	login := checkCookie(t, gatewayRequest(h, "/login", `{"password":"`+pairPassword+`"}`, nil), 30*24*time.Hour)
	code := pairCode(t, data)
	grouped := strings.ToLower(code[:4] + "-" + code[4:8] + " " + code[8:])
	device := checkCookie(t, gatewayRequest(h, "/pair", `{"code":"`+grouped+`"}`, nil), 365*24*time.Hour)
	dir := filepath.Join(data, ".web-gateway")
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 3 {
		t.Fatal("unexpected gateway files", err)
	}
	for _, file := range files {
		st, err := file.Info()
		if err != nil || runtime.GOOS != "windows" && st.Mode().Perm() != 0600 {
			t.Fatal("insecure file permissions")
		}
		b, err := os.ReadFile(filepath.Join(dir, file.Name()))
		if err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{pairPassword, code, login.Value, device.Value} {
			if strings.Contains(string(b), secret) {
				t.Fatal("plaintext persisted")
			}
		}
		if w := gatewayRequest(h, "/.web-gateway/"+file.Name(), "", device); w.Code != 404 {
			t.Fatal("private data reachable")
		}
	}
	h = gatewayForTest(t, data, pairPassword)
	for _, c := range []*http.Cookie{login, device} {
		if w := gatewayRequest(h, "/session", "", c); w.Code != 200 {
			t.Fatal("restart lost session")
		}
	}
	if w := gatewayRequest(h, "/pair", `{"code":"`+code+`"}`, nil); w.Code != 401 {
		t.Fatal("replay after restart")
	}
	if w := gatewayRequest(h, "/logout", "", device); w.Code != 204 || w.Result().Cookies()[0].MaxAge != -1 {
		t.Fatal("logout failed")
	}
	h = gatewayForTest(t, data, pairPassword)
	if gatewayRequest(h, "/session", "", device).Code != 401 || gatewayRequest(h, "/session", "", login).Code != 200 {
		t.Fatal("logout did not revoke exactly one session")
	}
	code = pairCode(t, data)
	h = gatewayForTest(t, data, "replacement")
	if gatewayRequest(h, "/session", "", login).Code != 401 || gatewayRequest(h, "/pair", `{"code":"`+code+`"}`, nil).Code != 401 {
		t.Fatal("password rotation did not invalidate sessions and codes")
	}
}

func TestPairBoundaries(t *testing.T) {
	data := t.TempDir()
	h := gatewayForTest(t, data, pairPassword)
	code := pairCode(t, data)
	body := `{"code":"` + code + `"}`
	for _, handler := range []http.Handler{New(core.Info{}, pairPassword), gatewayForTest(t, data, "")} {
		if gatewayRequest(handler, "/pair", body, nil).Code != 403 {
			t.Fatal("pairing enabled without a persistent protected gateway")
		}
	}
	if _, err := GeneratePairCode("", pairPassword); err == nil {
		t.Fatal("missing directory accepted")
	}
	if _, err := GeneratePairCode(data, "  "); err == nil {
		t.Fatal("empty password accepted")
	}
	for _, tc := range []struct {
		proto, origin, content, body string
		status                       int
	}{
		{"", "https://gateway.test", "application/json", body, 403},
		{"https", "https://other.test", "application/json", body, 403},
		{"https", "http://gateway.test", "application/json", body, 403},
		{"https", "", "application/json", body, 403},
		{"https", "https://gateway.test", "text/plain", body, 415},
		{"https", "https://gateway.test", "application/json", body + "{}", 401},
		{"https", "https://gateway.test", "application/json", body + strings.Repeat(" ", 1025), 401},
		{"https", "https://gateway.test", "application/json", `{"code":"BAD"}`, 401},
		{"https", "https://gateway.test", "application/json", body, 204},
	} {
		r := httptest.NewRequest("POST", "http://gateway.test/pair", strings.NewReader(tc.body))
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("X-Forwarded-Proto", tc.proto)
		r.Header.Set("Content-Type", tc.content)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status || strings.Contains(w.Body.String(), code) || (tc.status != 204 && len(w.Result().Cookies()) > 0) {
			t.Fatalf("unexpected response %d, want %d", w.Code, tc.status)
		}
		if w.Code == 204 {
			checkCookie(t, w, deviceLifetime)
		}
	}
}

func TestPairHTTPS(t *testing.T) {
	data := t.TempDir()
	server := httptest.NewTLSServer(gatewayForTest(t, data, pairPassword))
	defer server.Close()
	client := server.Client()
	client.Timeout = 5 * time.Second
	client.Jar, _ = cookiejar.New(nil)
	for _, tc := range []struct {
		method, path, body, contains string
		status                       int
	}{
		{"GET", "/", "", `type="password"`, 200},
		{"POST", "/pair", `{"code":"` + pairCode(t, data) + `"}`, "", 204},
		{"GET", "/session", "", `"protected":true`, 200},
		{"POST", "/logout", "", "", 204},
		{"GET", "/session", "", "请先登录", 401},
	} {
		req, err := http.NewRequestWithContext(t.Context(), tc.method, server.URL+tc.path, strings.NewReader(tc.body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", server.URL)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != tc.status || !strings.Contains(string(body), tc.contains) {
			t.Fatalf("%s %s: %d %v", tc.method, tc.path, resp.StatusCode, err)
		}
	}
}

func TestPairRotationAndReplay(t *testing.T) {
	data := t.TempDir()
	h := gatewayForTest(t, data, pairPassword)
	old, code := pairCode(t, data), pairCode(t, data)
	if gatewayRequest(h, "/pair", `{"code":"`+old+`"}`, nil).Code != 401 {
		t.Fatal("superseded code accepted")
	}
	results := make(chan int, 24)
	var wg sync.WaitGroup
	for range cap(results) {
		wg.Go(func() { results <- gatewayRequest(h, "/pair", `{"code":"`+code+`"}`, nil).Code })
	}
	wg.Wait()
	close(results)
	success := 0
	for status := range results {
		if status == 204 {
			success++
		} else if status != 401 {
			t.Fatal(status)
		}
	}
	if success != 1 {
		t.Fatalf("successful redemptions %d", success)
	}
}

func TestPairExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		data := t.TempDir()
		h := gatewayForTest(t, data, pairPassword)
		code := pairCode(t, data)
		time.Sleep(10 * time.Minute)
		if gatewayRequest(h, "/pair", `{"code":"`+code+`"}`, nil).Code != 401 {
			t.Fatal("expired code accepted")
		}
		code = pairCode(t, data)
		login := checkCookie(t, gatewayRequest(h, "/login", `{"password":"`+pairPassword+`"}`, nil), lifetime)
		device := checkCookie(t, gatewayRequest(h, "/pair", `{"code":"`+code+`"}`, nil), deviceLifetime)
		time.Sleep(lifetime)
		h = gatewayForTest(t, data, pairPassword)
		if gatewayRequest(h, "/session", "", login).Code != 401 || gatewayRequest(h, "/session", "", device).Code != 200 {
			t.Fatal("incorrect login lifetime")
		}
		time.Sleep(deviceLifetime - lifetime)
		if gatewayRequest(h, "/session", "", device).Code != 401 {
			t.Fatal("expired device session accepted")
		}
	})
}

func TestPersistentGatewayWriteFailure(t *testing.T) {
	data := t.TempDir()
	h := gatewayForTest(t, data, pairPassword)
	code := pairCode(t, data)
	path := filepath.Join(data, ".web-gateway", sessionsFile)
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	w := gatewayRequest(h, "/pair", `{"code":"`+code+`"}`, nil)
	if w.Code != 500 || len(w.Result().Cookies()) != 0 {
		t.Fatal("issued uncommitted session")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("bad store"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewPersistent(core.Info{}, pairPassword, data); err == nil {
		t.Fatal("accepted invalid store")
	}
}
