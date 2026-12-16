package yt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const testWebCookie = "LOGIN_INFO=synthetic-web-session"

func webPlaybackConfig(t *testing.T, response func() string) Config {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || (r.URL.Path != "/" && r.URL.Path != "/account") || r.URL.Query().Get("hl") != "zh-CN" || r.Header.Get("Cookie") != testWebCookie {
			t.Errorf("unexpected verification request to %s", r.URL)
			http.Error(w, "invalid verification", http.StatusBadRequest)
			return
		}
		fmt.Fprintf(w, `<script>ytcfg.set({"INNERTUBE_CLIENT_VERSION":"test",%s});</script>`, response())
	}))
	t.Cleanup(srv.Close)
	return Config{
		ProfileDir: t.TempDir(), HTTPClient: srv.Client(), BaseURL: srv.URL,
		WebCookies: func() string { return testWebCookie }, RequireWebConsent: true,
	}
}

func webTestLogin(t *testing.T, c *Client, id string) {
	t.Helper()
	c.mu.Lock()
	c.replaceSessionLocked(persistedSession{
		OAuth:   &oauthToken{DeviceID: id, AccessToken: "private-access", RefreshToken: "private-refresh"},
		Account: Account{Name: "name-" + id},
	})
	c.mu.Unlock()
	if err := c.saveSession(); err != nil {
		t.Fatal(err)
	}
}

func TestWebPlaybackConsentAndRestart(t *testing.T) {
	cfg := webPlaybackConfig(t, func() string {
		return `"LOGGED_IN":true,"CHANNEL_ID":"UCviewer"`
	})
	var c *Client
	reads := 0
	cfg.WebCookies = func() string {
		if !c.mu.TryLock() {
			t.Fatal("WebCookies called under client lock")
		}
		c.mu.Unlock()
		reads++
		return " " + testWebCookie + " "
	}
	c = New(cfg)
	webTestLogin(t, c, "private-device")
	if c.WebPlaybackEnabled() || reads != 0 {
		t.Fatal("TV login authorized or read website credentials")
	}
	acc, err := c.EnableWebPlayback(t.Context())
	if err != nil || acc.ChannelID != "UCviewer" || reads != 1 {
		t.Fatalf("enable: account=%+v reads=%d err=%v", acc, reads, err)
	}
	raw, err := os.ReadFile(filepath.Join(cfg.ProfileDir, "youtube-web-playback.json"))
	if err != nil {
		t.Fatal(err)
	}
	var data map[string]string
	if err := json.Unmarshal(raw, &data); err != nil || len(data) != 2 || data["channelId"] != acc.ChannelID ||
		data["accountHash"] != webPlaybackHash("private-device") || strings.Contains(string(raw), "private-") ||
		strings.Contains(string(raw), "synthetic-web-session") {
		t.Fatal("unexpected fields or private data in the web playback preference")
	}
	c = New(cfg)
	ok, channel, rev := c.webPlaybackChoice()
	if !ok || channel != acc.ChannelID || reads != 1 || c.CurrentAccount().Name != "name-private-device" {
		t.Fatal("restart did not restore the web choice independently of the TV session")
	}
	if err := c.DisableWebPlayback(); err != nil {
		t.Fatal(err)
	}
	if ok, channel, now := c.webPlaybackChoice(); ok || channel != "" || now == rev || New(cfg).WebPlaybackEnabled() {
		t.Fatal("disabled choice was reused")
	}
	if err := c.DisableWebPlayback(); err != nil {
		t.Fatal(err)
	}
}

func TestWebPlaybackWebOnlyAndImplicitConsent(t *testing.T) {
	cfg := webPlaybackConfig(t, func() string { return `"LOGGED_IN":true` })
	c := New(cfg)
	if _, err := c.EnableWebPlayback(t.Context()); err != nil {
		t.Fatal(err)
	}
	if enabled, id, _ := New(cfg).webPlaybackChoice(); !enabled || id != "" || c.HasSession() {
		t.Fatal("website-only sign-in without a channel should work independently")
	}
	webTestLogin(t, c, "other-device")
	if c.WebPlaybackEnabled() || New(cfg).WebPlaybackEnabled() {
		t.Fatal("website-only consent transferred to another account")
	}
	cfg.ProfileDir = ""
	c = New(cfg)
	if _, err := c.EnableWebPlayback(t.Context()); err != nil || !c.WebPlaybackEnabled() || New(cfg).WebPlaybackEnabled() {
		t.Fatalf("memory-only consent: %v", err)
	}
	cfg.RequireWebConsent = false
	if !New(cfg).WebPlaybackEnabled() || New(Config{}).WebPlaybackEnabled() {
		t.Fatal("implicit consent must require a cookie source")
	}
}

func TestWebPlaybackRejectsInvalidConsent(t *testing.T) {
	cfg := webPlaybackConfig(t, func() string { return `"LOGGED_IN":false` })
	path := filepath.Join(cfg.ProfileDir, webPlaybackFilename)
	for _, body := range []string{"{", "{}", `{"accountHash":"somebody-else"}`} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if New(cfg).WebPlaybackEnabled() {
			t.Fatal("invalid saved permission accepted")
		}
	}
	for _, cookies := range []func() string{nil, func() string { return " " }, cfg.WebCookies} {
		cfg.WebCookies = cookies
		c := New(cfg)
		if _, err := c.EnableWebPlayback(t.Context()); err == nil || c.WebPlaybackEnabled() {
			t.Fatal("missing or expired web session accepted")
		}
	}
}

func TestWebPlaybackSaveFailure(t *testing.T) {
	cfg := webPlaybackConfig(t, func() string { return `"LOGGED_IN":true` })
	c := New(cfg)
	// A directory at the target makes the final atomic rename fail.
	if err := os.Mkdir(c.webPlaybackPath(), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := c.EnableWebPlayback(t.Context()); err == nil || c.WebPlaybackEnabled() {
		t.Fatal("uncommitted choice became active")
	}
	if entries, err := os.ReadDir(cfg.ProfileDir); err != nil || len(entries) != 1 {
		t.Fatalf("left a staging file: %v %v", entries, err)
	}
}

func TestWebPlaybackDisabledDuringCookieRead(t *testing.T) {
	cfg := webPlaybackConfig(t, func() string { t.Error("sent credentials after disable"); return `"LOGGED_IN":true` })
	var c *Client
	cfg.WebCookies = func() string {
		if err := c.DisableWebPlayback(); err != nil {
			t.Fatal(err)
		}
		return testWebCookie
	}
	c = New(cfg)
	if _, err := c.EnableWebPlayback(t.Context()); !errors.Is(err, context.Canceled) || c.WebPlaybackEnabled() {
		t.Fatalf("superseded cookie read: %v", err)
	}
}

func TestWebPlaybackPendingVerification(t *testing.T) {
	for _, action := range []string{"disable", "cancel", "switch-back", "newer", "logout-sync"} {
		t.Run(action, func(t *testing.T) {
			entered, gate := make(chan struct{}), make(chan struct{})
			release := sync.OnceFunc(func() { close(gate) })
			defer release()
			var requests atomic.Int32
			cfg := webPlaybackConfig(t, func() string {
				if requests.Add(1) == 1 {
					close(entered)
					<-gate
					return `"LOGGED_IN":true,"CHANNEL_ID":"UCold"`
				}
				return `"LOGGED_IN":true,"CHANNEL_ID":"UCnew"`
			})
			c := New(cfg)
			if action == "switch-back" {
				webTestLogin(t, c, "B")
			}
			webTestLogin(t, c, "A")
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			done := make(chan error, 1)
			go func() { _, err := c.EnableWebPlayback(ctx); done <- err }()
			select {
			case <-entered:
			case err := <-done:
				t.Fatalf("verification did not run: %v", err)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			switch action {
			case "disable":
				if err := c.DisableWebPlayback(); err != nil {
					t.Fatal(err)
				}
			case "cancel":
				cancel()
			case "logout-sync":
				if err := c.LogoutSync(); err != nil {
					t.Fatal(err)
				}
			case "switch-back":
				for _, id := range []string{"B", "A"} {
					if err := c.SwitchAccount(id); err != nil {
						t.Fatal(err)
					}
				}
			case "newer":
				if _, err := c.EnableWebPlayback(ctx); err != nil {
					t.Fatal(err)
				}
			}
			release()
			if err := <-done; err == nil {
				t.Fatal("obsolete verification was accepted")
			}
			for _, client := range []*Client{c, New(cfg)} {
				enabled, channel, _ := client.webPlaybackChoice()
				if enabled != (action == "newer") || enabled && channel != "UCnew" {
					t.Fatalf("stale grant: enabled=%t channel=%q", enabled, channel)
				}
			}
		})
	}
}

func TestLogoutSyncKeepsVerifiedWebsiteAfterRestart(t *testing.T) {
	cfg := webPlaybackConfig(t, func() string { return `"LOGGED_IN":true,"CHANNEL_ID":"UCviewer"` })
	c := New(cfg)
	webTestLogin(t, c, "A")
	if _, err := c.EnableWebPlayback(t.Context()); err != nil {
		t.Fatal(err)
	}
	cfg.WebCookies = func() string { t.Error("logout read browser cookies"); return "" }
	tr := make(sessionTransport)
	cfg.HTTPClient = &http.Client{Transport: tr, Timeout: 5 * time.Second}
	c = New(cfg)
	before, _, rev := c.webPlaybackChoice()
	if !before || !c.HasSession() {
		t.Fatal("restart failed to restore the two independent sign-ins")
	}
	done := make(chan error, 1)
	go func() {
		_, err := c.ensureAccessToken(t.Context(), true)
		done <- err
	}()
	refresh := tr.next(t, tokenPath)
	if err := c.LogoutSync(); err != nil {
		t.Fatal(err)
	}
	refresh.respond(http.StatusOK, `{"access_token":"late-token"}`)
	if err := <-done; !errors.Is(err, ErrNeedLogin) {
		t.Fatalf("late TV refresh after logout: %v", err)
	}
	if _, _, now := c.webPlaybackChoice(); rev == now {
		t.Fatal("a pending watch would still see the old playback revision")
	}
	for _, client := range []*Client{c, New(cfg)} {
		on, channel, _ := client.webPlaybackChoice()
		if client.HasSession() || len(client.Accounts()) != 0 || !on || channel != "UCviewer" {
			t.Fatalf("expected web only, got TV=%v web=%v channel=%q", client.HasSession(), on, channel)
		}
	}
	if err := c.LogoutSync(); err != nil || !c.WebPlaybackEnabled() {
		t.Fatalf("repeated sync logout disrupted the website: %v", err)
	}
	webTestLogin(t, c, "B")
	if c.WebPlaybackEnabled() || New(cfg).WebPlaybackEnabled() {
		t.Fatal("the web-only choice transferred to a new TV account")
	}
	if err := c.LogoutSync(); err != nil {
		t.Fatal(err)
	}
	if c.WebPlaybackEnabled() || New(cfg).WebPlaybackEnabled() {
		t.Fatal("an inactive, stale web-only preference was restored on logout")
	}
}

func TestExpiredSyncDoesNotExpireWebsite(t *testing.T) {
	cfg := webPlaybackConfig(t, func() string { return `"LOGGED_IN":true,"CHANNEL_ID":"UCviewer"` })
	c := New(cfg)
	webTestLogin(t, c, "A")
	if _, err := c.EnableWebPlayback(t.Context()); err != nil {
		t.Fatal(err)
	}
	cfg.WebCookies = func() string { t.Fatal("sync token refresh accessed the website"); return "" }
	tr := make(sessionTransport)
	cfg.HTTPClient = &http.Client{Transport: tr, Timeout: 5 * time.Second}
	c = New(cfg)
	done := make(chan error, 1)
	go func() {
		_, err := c.ensureAccessToken(t.Context(), true)
		done <- err
	}()
	tr.next(t, tokenPath).respond(http.StatusBadRequest, `{"error":"invalid_grant"}`)
	if err := <-done; !errors.Is(err, ErrNeedLogin) {
		t.Fatalf("expected invalidated sync token, got %v", err)
	}
	for _, client := range []*Client{c, New(cfg)} {
		on, channel, _ := client.webPlaybackChoice()
		if client.HasSession() || len(client.Accounts()) != 0 || !on || channel != "UCviewer" {
			t.Fatal("sync revocation must drop its token and preserve the separately approved web account")
		}
	}
}

func TestLogoutSyncWithAnotherTVAccount(t *testing.T) {
	cfg := webPlaybackConfig(t, func() string { return `"LOGGED_IN":true` })
	c := New(cfg)
	webTestLogin(t, c, "A")
	webTestLogin(t, c, "B")
	if _, err := c.EnableWebPlayback(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := c.LogoutSync(); err != nil {
		t.Fatal(err)
	}
	for _, client := range []*Client{c, New(cfg)} {
		accounts := client.Accounts()
		if len(accounts) != 1 || accounts[0].ID != "A" || !accounts[0].Active || client.WebPlaybackEnabled() {
			t.Fatal("the remaining TV account must require its own website confirmation")
		}
	}
	if _, err := os.Stat(c.webPlaybackPath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected old playback permission to be removed, got %v", err)
	}
}

func TestLogoutSyncInvalidatesPendingDeviceLogin(t *testing.T) {
	cfg := webPlaybackConfig(t, func() string { return `"LOGGED_IN":true` })
	if _, err := New(cfg).EnableWebPlayback(t.Context()); err != nil {
		t.Fatal(err)
	}
	tr := make(sessionTransport)
	cfg.HTTPClient = &http.Client{Transport: tr, Timeout: 5 * time.Second}
	c := New(cfg)
	done := pollSession(t.Context(), c, "device-code")
	pending := tr.next(t, tokenPath)
	if err := c.LogoutSync(); err != nil {
		t.Fatal(err)
	}
	pending.respond(http.StatusOK, `{"access_token":"access-A","refresh_token":"refresh-A"}`)
	if err := <-done; !errors.Is(err, ErrNeedLogin) {
		t.Fatalf("late device login after sync logout: %v", err)
	}
	for _, client := range []*Client{c, New(cfg)} {
		if client.HasSession() || !client.WebPlaybackEnabled() {
			t.Fatal("late login changed an independent web session")
		}
	}
}

func TestLogoutSyncPersistenceFailure(t *testing.T) {
	for _, blocked := range []string{accountsFilename, webPlaybackFilename} {
		t.Run(blocked, func(t *testing.T) {
			cfg := webPlaybackConfig(t, func() string { return `"LOGGED_IN":true` })
			c := New(cfg)
			webTestLogin(t, c, "A")
			if _, err := c.EnableWebPlayback(t.Context()); err != nil {
				t.Fatal(err)
			}
			// A nonempty directory cannot be removed or replaced by a file.
			path := filepath.Join(cfg.ProfileDir, blocked)
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Join(path, "child"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := c.LogoutSync(); err == nil {
				t.Fatal("logout did not report the failed save")
			}
			for _, client := range []*Client{c, New(cfg)} {
				// A failed TV logout is retryable. If the TV logout already
				// succeeded, a failed consent rewrite must leave playback off.
				want := blocked == accountsFilename
				if client.HasSession() != want || client.WebPlaybackEnabled() != want {
					t.Fatalf("unexpected TV=%v web=%v", client.HasSession(), client.WebPlaybackEnabled())
				}
			}
			if tmp, err := filepath.Glob(filepath.Join(cfg.ProfileDir, "*.tmp")); err != nil || len(tmp) != 0 {
				t.Fatalf("left temporary files: %v %v", tmp, err)
			}
		})
	}
}
