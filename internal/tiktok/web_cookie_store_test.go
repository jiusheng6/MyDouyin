package tiktok

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"douyin/internal/dy"
)

func webTestWrite(t *testing.T, path string, body []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestWebTikTokStorageMigration(t *testing.T) {
	local := isolateTikTokConfigDir(t)
	data := t.TempDir()
	master := bytes.Repeat([]byte{27}, 32)
	key := filepath.Join(t.TempDir(), "key")
	webTestWrite(t, key, []byte(hex.EncodeToString(master)+"\n"))
	legacy := filepath.Join(data, "TikTok", "cookies.json")
	fixture := []dy.Cookie{{Name: "sessionid", Value: "example-first-session", Domain: ".tiktok.com"}}
	raw, _ := json.Marshal(fixture)
	webTestWrite(t, legacy, raw)
	webTestWrite(t, filepath.Join(local, "cookies.json"), []byte("desktop untouched"))
	if _, err := OpenWebCookieStore(data, key+".missing"); !errors.Is(err, ErrCookieStore) {
		t.Fatal("missing key accepted")
	}
	if b, _ := os.ReadFile(legacy); !bytes.Equal(b, raw) {
		t.Fatal("failed migration lost session")
	}
	s, err := OpenWebCookieStore(data, key)
	if err != nil {
		t.Fatal(err)
	}
	mustNotExist(t, legacy)
	sealed, err := os.ReadFile(s.paths.protected)
	if err != nil || len(sealed) == 0 || bytes.Contains(sealed, []byte(fixture[0].Value)) {
		t.Fatal("no protected server file")
	}
	direct, _ := aes.NewCipher(master)
	aead, _ := cipher.NewGCMWithRandomNonce(direct)
	if _, err := aead.Open(nil, nil, sealed, []byte(webCookieContext)); err == nil {
		t.Fatal("used PandaLive master directly")
	}
	if got, err := s.CookiesJSON(); err != nil || !bytes.Equal(got, raw) {
		t.Fatal("browser seeds lost")
	}
	if _, err := OpenWebCookieStore(data, ""); !errors.Is(err, ErrCookieStore) {
		t.Fatal("allowed downgrade")
	}
	client, err := NewWithWebStore(s)
	if err != nil || !client.HasSession() {
		t.Fatal("logged-out after migration")
	}
	client.SetWeb(&stubWeb{cookies: []dy.Cookie{{Name: "guest", Value: "guest"}}})
	client.SyncCookies()
	if !client.HasSession() {
		t.Fatal("guest sync overwrote saved login")
	}
	fixture[0].Value = "example-new-session"
	if err = client.SaveCookies(fixture); err != nil {
		t.Fatal(err)
	}
	s, err = OpenWebCookieStore(data, key)
	if err != nil {
		t.Fatal(err)
	}
	client, err = NewWithWebStore(s)
	if err != nil || client.cookies().sessionID != fixture[0].Value {
		t.Fatal("account switch lost on restart")
	}
	if err := client.Logout(); err != nil || s.HasSavedLogin() {
		t.Fatal("logout failed")
	}
	client.SetWeb(&stubWeb{cookies: fixture})
	client.SyncCookies()
	if client.HasSession() || s.HasSavedLogin() {
		t.Fatal("browser resurrected old login")
	}
	mustNotExist(t, legacy)
	if got, _ := os.ReadFile(filepath.Join(local, "cookies.json")); string(got) != "desktop untouched" {
		t.Fatal("touched desktop cookie store")
	}
}
func TestWebTikTokStorageFailClosed(t *testing.T) {
	data := t.TempDir()
	key := filepath.Join(t.TempDir(), "key")
	webTestWrite(t, key, bytes.Repeat([]byte{32}, 32))
	s, err := OpenWebCookieStore(data, key)
	if err != nil {
		t.Fatal(err)
	}
	c, err := NewWithWebStore(s)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SaveCookies([]dy.Cookie{{Name: "sessionid", Value: "fake"}}); err != nil {
		t.Fatal(err)
	}
	sealed, _ := os.ReadFile(s.paths.protected)
	webTestWrite(t, s.paths.legacy, []byte("[]"))
	for _, master := range [][]byte{bytes.Repeat([]byte{87}, 32), []byte("too short"), bytes.Repeat([]byte{32}, 32)} {
		webTestWrite(t, key, master)
		if _, err := OpenWebCookieStore(data, key); !errors.Is(err, ErrCookieStore) {
			t.Fatal("accepted unavailable key or conflicting account")
		}
		if got, _ := os.ReadFile(s.paths.protected); !bytes.Equal(got, sealed) {
			t.Fatal("overwrote sealed file")
		}
		if got, _ := os.ReadFile(s.paths.legacy); string(got) != "[]" {
			t.Fatal("deleted different legacy file")
		}
	}
	sealed[0] ^= 1
	webTestWrite(t, s.paths.protected, sealed)
	if _, err := OpenWebCookieStore(data, key); !errors.Is(err, ErrCookieStore) {
		t.Fatal("accepted corrupt ciphertext")
	}
	if err := c.ReloadCookies(); !errors.Is(err, ErrCookieStore) || !c.HasSession() {
		t.Fatal("failed reload lost active account")
	}
}
