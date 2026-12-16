package core

import (
	"bytes"
	"douyin/internal/companion"
	"douyin/internal/dy"
	"douyin/internal/tiktok"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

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
