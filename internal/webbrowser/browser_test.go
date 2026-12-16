package webbrowser

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"douyin/internal/dy"
)

func TestOnlyServerBrowserOrigins(t *testing.T) {
	for _, tt := range []struct {
		page           string
		blank, allowed bool
	}{
		{blankURL, true, true},
		{blankURL, false, false},
		{blankURL + "?next=other", true, false},
		{"https://www.tiktok.com/explore", false, true},
		{"https://www.tiktok.com/live", false, true},
		{"https://www.tiktok.com/foryou?lang=en", false, true},
		{"https://www.tiktok.com/explore", true, false},
		{"https://www.tiktok.com/@unknown", false, false},
		{"https://www.tiktok.com:8443/explore", false, false},
		{"https://www.tiktok.com.evil.test/explore", false, false},
		{"https://example.test@www.tiktok.com/explore", false, false},
		{"https://www.tiktok.com/%65xplore", false, false},
		{"http://www.tiktok.com/explore", false, false},
		{"http://127.0.0.1/", false, false},
		{"file:///tmp/foo", false, false},
	} {
		if got := allowed(tt.page, tt.blank); got != tt.allowed {
			t.Errorf("allowed(%s, %t) = %t", tt.page, tt.blank, got)
		}
	}
	var b Browser
	if _, _, err := b.Eval(t.Context(), blankURL, "", true, []dy.Cookie{{Name: "test"}}); !errors.Is(err, errTarget) {
		t.Fatal(err)
	}
}

func TestServerBrowserEnvironmentIsolated(t *testing.T) {
	for _, name := range []string{"MYDOUYIN_WEB_PASSWORD", "MYDOUYIN_PANDA_KEY_FILE", "MYDOUYIN_DATA_DIR", "MYDOUYIN_PROXY", "NODE_OPTIONS", "HTTPS_PROXY", "XDG_CONFIG_HOME", "HOME"} {
		t.Setenv(name, "test-secret")
	}
	env := strings.Join(childEnv("fresh-profile", "chromium"), "\n")
	if strings.Contains(env, "test-secret") || !strings.Contains(env, "HOME=fresh-profile") {
		t.Fatal("browser inherited server environment")
	}
}

// Opt-in integration test. The Chromium origin document is fulfilled in the
// helper. No login, real profile, server or external platform is used.
func TestServerBrowserOffline(t *testing.T) {
	binary := os.Getenv("MYDOUYIN_TEST_CHROMIUM")
	if binary == "" {
		t.Skip("set MYDOUYIN_TEST_CHROMIUM to run the offline Chromium integration test")
	}
	b, err := New(binary)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	if err := b.Check(ctx); err != nil {
		t.Fatal(err)
	}
	for _, s := range []struct{ code, want string }{
		{"(async () => { window.n = 41; return true })().then(JSON.stringify)", "true"},
		{"(async () => { return window.n + 1 })().then(JSON.stringify)", "42"},
		{"Promise.resolve(JSON.stringify(document.cookie === ''))", "true"},
	} {
		r, cs, err := b.Eval(ctx, blankURL, s.code, true, nil)
		if err != nil || string(r) != s.want || len(cs) > 0 {
			t.Fatalf("result %q, cookies=%d, err=%v", r, len(cs), err)
		}
	}
	stalled, stop := context.WithTimeout(ctx, 150*time.Millisecond)
	defer stop()
	if _, _, err := b.Eval(stalled, blankURL, "new Promise(() => {})", true, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("stalled page not cancelled: %v", err)
	}
	if err := b.Check(ctx); err != nil {
		t.Fatalf("restart: %v", err)
	}
	b.Close()
	if _, _, err := b.Eval(ctx, blankURL, "", true, nil); !errors.Is(err, errBrowser) {
		t.Fatalf("closed browser started: %v", err)
	}
}
