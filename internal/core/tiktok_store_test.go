package core

import (
	"bytes"
	"context"
	"douyin/internal/companion"
	"douyin/internal/dy"
	"douyin/internal/tiktok"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type testVerificationBrowser struct {
	stubServerBrowser
	last      tiktok.VerifyRequest
	reply     []dy.Cookie
	forgotten bool
}

func (b *testVerificationBrowser) VerifyTikTok(_ context.Context, _ string, input tiktok.VerifyRequest, _ []dy.Cookie) (tiktok.VerifyView, []dy.Cookie, error) {
	b.last = input
	return tiktok.VerifyView{State: "closed"}, b.reply, nil
}

func (b *testVerificationBrowser) ForgetTikTok() { b.forgotten = true }

func TestTikTokVerificationProtectsGrant(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "key")
	if err := os.WriteFile(path, bytes.Repeat([]byte{2}, 32), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := tiktok.OpenWebCookieStore(root, path)
	if err != nil {
		t.Fatal(err)
	}
	b := &testVerificationBrowser{}
	c := &Core{env: &env{bridge: &bridge{browser: b}, tiktokStore: store, profileDir: filepath.Join(root, "Douyin"), settings: openSettings("")}, modes: map[Mode]*lazyMode{ModeTikTok: {mode: ModeTikTok}}}
	c.sync = newWebDAVSync(c)
	finish := tiktok.VerifyRequest{Action: "finish", Lease: strings.Repeat("a", 64)}
	verify := func() error { _, err := c.TikTokBrowser(t.Context(), "owner", finish); return err }
	if err := verify(); !errors.Is(err, tiktok.ErrNeedLogin) {
		t.Fatalf("guest: %v", err)
	}
	m := c.signInMode(ModeTikTok).(*ttMode)
	login := dy.Cookie{Name: "sessionid", Value: "test-login", Domain: ".tiktok.com", Path: "/"}
	if err := m.c.SaveCookies([]dy.Cookie{login}); err != nil {
		t.Fatal(err)
	}
	open := tiktok.VerifyRequest{Action: "open_comments", Lease: finish.Lease, VideoID: "1234567890123456789"}
	for _, video := range []dy.Video{
		{}, {ID: open.VideoID, AuthorHandle: "../login"}, {ID: "10", AuthorHandle: "other"},
		{ID: open.VideoID, AuthorHandle: "host", Live: &dy.Live{}},
	} {
		m.videos.put(open.VideoID, video)
		if _, err := c.TikTokBrowser(t.Context(), "owner", open); !errors.Is(err, tiktok.ErrVerificationVideo) || b.last.Action != "" {
			t.Fatalf("invalid video reached browser: %v", err)
		}
	}
	m.videos.put(open.VideoID, dy.Video{ID: open.VideoID, AuthorHandle: "creator.1"})
	if _, err := c.TikTokBrowser(t.Context(), "owner", open); err != nil || b.last.Author != "creator.1" || b.last.VideoID != open.VideoID {
		t.Fatalf("missing cached video: %v", err)
	}
	changed := login
	changed.Value = "other"
	for _, reply := range [][]dy.Cookie{nil, {changed}} {
		b.reply = reply
		if err := verify(); !errors.Is(err, tiktok.ErrNeedLogin) {
			t.Fatalf("changed login accepted: %v", err)
		}
		if got := c.env.seedCookies("tiktok", webHome["tiktok"]); len(got) != 1 || got[0].Value != login.Value {
			t.Fatal("original grant lost")
		}
	}
	b.reply = []dy.Cookie{login, {Name: "ttwid", Value: "renewed", Domain: ".tiktok.com", Path: "/"}}
	if err := verify(); err != nil {
		t.Fatal(err)
	}
	if got := c.env.seedCookies("tiktok", webHome["tiktok"]); len(got) != 2 {
		t.Fatal("same-account cookies not persisted")
	}
	if err := m.Logout(t.Context()); err != nil || !b.forgotten || !errors.Is(verify(), tiktok.ErrNeedLogin) {
		t.Fatal("browser left open after logout")
	}
	for _, p := range []string{"TikTok/cookies.web.sealed", "TikTok/BROWSER.web.sealed", "TikTok/browser.web.sealed.tmp", `TikTok/..\TikTok\browser.web.sealed`} {
		if _, ok := importPath(p); ok {
			t.Fatalf("untrusted companion can overwrite %s", p)
		}
	}
}

func TestWebTikTokSealedSession(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(path, bytes.Repeat([]byte{19}, 32), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := tiktok.OpenWebCookieStore(root, path)
	if err != nil {
		t.Fatal(err)
	}
	c := &Core{env: &env{tiktokStore: store, profileDir: filepath.Join(root, "Douyin"), settings: openSettings("")}, modes: map[Mode]*lazyMode{ModeTikTok: {mode: ModeTikTok}}}
	c.sync = newWebDAVSync(c)
	status, err := c.authStatus(httptest.NewRequest("GET", "/api/v1/auth/status", nil))
	if err != nil {
		t.Fatal(err)
	}
	first := status.(map[string]any)["modes"].(map[Mode]AuthState)[ModeTikTok]
	if !first.CanImport || first.SignedIn || c.signInMode(ModeTikTok) != nil || status.(map[string]any)["tikTokSealed"] != true {
		t.Fatal("first grant unavailable or mode loaded prematurely")
	}
	client, err := tiktok.NewWithWebStore(store)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.SaveCookies([]dy.Cookie{{Name: "sessionid", Value: "example-server", Domain: ".tiktok.com"}}); err != nil {
		t.Fatal(err)
	}
	if a := c.signInMode(ModeTikTok); a == nil || !a.Auth(t.Context()).SignedIn {
		t.Fatal("mode list did not see the sealed account")
	}
	if got := c.env.seedCookies("tiktok", webHome["tiktok"]); len(got) != 1 || got[0].Value != "example-server" {
		t.Fatal("missing browser seeds")
	}
	if got := c.env.seedCookies("tiktok", "https://www.tiktok.com.invalid/explore"); len(got) != 0 {
		t.Fatal("seeded foreign origin")
	}
	rel := sessionFiles[ModeTikTok]
	if n, err := c.importFiles([]companion.File{{Path: rel, Data: []byte("[]")}}); n != 0 || err != nil {
		t.Fatal("allowed generic unsealed import")
	}
	if _, err := os.Stat(filepath.Join(root, rel)); !os.IsNotExist(err) {
		t.Fatal("created plaintext")
	}
	if err := os.WriteFile(filepath.Join(root, rel), []byte("[]"), 0600); err != nil {
		t.Fatal(err)
	}
	if len(c.accountFiles()) != 0 {
		t.Fatal("included TikTok in WebDAV")
	}
	if err := client.Logout(); err != nil {
		t.Fatal(err)
	}
	if got := c.env.seedCookies("tiktok", webHome["tiktok"]); len(got) != 0 {
		t.Fatal("stale seeds after logout")
	}
}
