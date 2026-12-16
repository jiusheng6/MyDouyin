package tiktok

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"douyin/internal/dy"
)

const testOrigins = `[{"origin":"https://www.tiktok.com","localStorage":[{"name":"some-key","value":"local-marker"}],"indexedDB":[{"name":"db-marker","version":1,"stores":[]}]}]`

func TestWebTikTokBrowserScope(t *testing.T) {
	data := t.TempDir()
	key := filepath.Join(t.TempDir(), "key")
	webTestWrite(t, key, bytes.Repeat([]byte{17}, 32))
	open := func() *WebCookieStore {
		s, err := OpenWebCookieStore(data, key)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	c, err := NewWithWebStore(s)
	if err != nil {
		t.Fatal(err)
	}
	cs := []dy.Cookie{
		{Name: "sessionid", Value: "first-login", Domain: ".tiktok.com", Path: "/"},
		{Name: "msToken", Value: "rolling", Domain: ".tiktok.com"},
		{Name: "sid_tt", Value: "second-marker", Domain: "www.tiktok.com"},
	}
	if scope, err := s.BrowserScope(nil); err != nil || scope != "" {
		t.Fatal("guest profile enabled")
	}
	if scope, err := s.BrowserScope(cs); !errors.Is(err, ErrCookieStore) || scope != "" {
		t.Fatal("accepted an unsaved session")
	}
	if err := c.SaveCookies(cs); err != nil {
		t.Fatal(err)
	}
	scope, err := s.BrowserScope(cs)
	if err != nil || scope == "" || strings.Contains(scope, cs[0].Value) {
		t.Fatal("missing or unsafe scope")
	}
	if got, err := s.BrowserOrigins(scope); got != nil || err != nil {
		t.Fatal("existing authorization should survive upgrade with no snapshot")
	}
	if err := s.SaveBrowserOrigins(scope, json.RawMessage(testOrigins)); err != nil {
		t.Fatal(err)
	}
	path := s.originsFile()
	info, err := os.Stat(path)
	if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatal("expected a private snapshot")
	}
	sealed, err := os.ReadFile(path)
	if err != nil || bytes.Contains(sealed, []byte("local-marker")) || bytes.Contains(sealed, []byte("db-marker")) {
		t.Fatal("failed to seal browser storage")
	}
	if _, err := s.Unprotect(sealed); err == nil {
		t.Fatal("origins and login cookies must be domain separated")
	}
	mustNotExist(t, path+".tmp")
	cs[0], cs[2] = cs[2], cs[0]
	cs[1].Value = "renewed"
	cs[2].Expires = 4102444800
	if err := c.SaveCookies(cs); err != nil {
		t.Fatal(err)
	}
	s = open()
	if after, err := s.BrowserScope(cs); err != nil || scope != after {
		t.Fatal("same login changed browser scope")
	}
	if got, err := s.BrowserOrigins(scope); err != nil || string(got) != testOrigins {
		t.Fatal("missing LocalStorage or IndexedDB after restart")
	}
	c, err = NewWithWebStore(s)
	if err != nil {
		t.Fatal(err)
	}
	cs[0].Value = "changed-login"
	if err := c.SaveCookies(cs); err != nil {
		t.Fatal(err)
	}
	mustNotExist(t, path)
	if err := s.SaveBrowserOrigins(scope, json.RawMessage(testOrigins)); !errors.Is(err, ErrCookieStore) {
		t.Fatal("old worker restored a previous session")
	}
	next, err := s.BrowserScope(cs)
	if err != nil || next == scope || next == "" {
		t.Fatal("account did not change scopes")
	}
	webTestWrite(t, path, sealed)
	if got, err := s.BrowserOrigins(next); got != nil || !errors.Is(err, ErrCookieStore) {
		t.Fatal("cross-account snapshot restored")
	}
	if err := s.SaveBrowserOrigins(next, json.RawMessage(testOrigins)); err != nil {
		t.Fatal(err)
	}
	webTestWrite(t, path+".tmp", sealed)
	if err := c.Logout(); err != nil {
		t.Fatal(err)
	}
	mustNotExist(t, path)
	mustNotExist(t, path+".tmp")
	if err := s.SaveBrowserOrigins(next, json.RawMessage(testOrigins)); !errors.Is(err, ErrCookieStore) {
		t.Fatal("logged-out worker restored its state")
	}
}

func TestWebTikTokBrowserSnapshotValidation(t *testing.T) {
	data := t.TempDir()
	key := filepath.Join(t.TempDir(), "key")
	webTestWrite(t, key, bytes.Repeat([]byte{26}, 32))
	s, err := OpenWebCookieStore(data, key)
	if err != nil {
		t.Fatal(err)
	}
	cs := []dy.Cookie{{Name: "sessionid", Value: "fixture", Domain: ".tiktok.com"}}
	raw, _ := json.Marshal(cs)
	if err := s.save(raw); err != nil {
		t.Fatal(err)
	}
	scope, err := s.BrowserScope(cs)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SaveBrowserOrigins(scope, json.RawMessage(testOrigins)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		"", "null", "{}", "[null]", "[{}]",
		`[{"origin":"https://www.tiktok.com","cookies":[] }]`,
		`[{"origin":"https://www.tiktok.com","localStorage":{}}]`,
		`[{"origin":"https://www.tiktok.com.evil.example"}]`,
		`[{"origin":"https://elsewhere.example","Origin":"https://www.tiktok.com"}]`,
		`[{"origin":"https://www.tiktok.com"},{"origin":"https://elsewhere.example"}]`,
		testOrigins + strings.Repeat(" ", maxBrowserOrigins),
	} {
		if err := s.SaveBrowserOrigins(scope, json.RawMessage(bad)); !errors.Is(err, ErrCookieStore) {
			t.Fatal("invalid browser state accepted")
		}
	}
	if got, err := s.BrowserOrigins(scope); err != nil || string(got) != testOrigins {
		t.Fatal("invalid writes damaged saved state")
	}
	webTestWrite(t, s.originsFile(), []byte("damaged"))
	if got, err := s.BrowserOrigins(scope); got != nil || !errors.Is(err, ErrCookieStore) {
		t.Fatal("corrupt snapshot restored")
	}
	if got, err := s.CookiesJSON(); err != nil || !bytes.Equal(got, raw) {
		t.Fatal("snapshot damage affected authorization")
	}
	if err := s.SaveBrowserOrigins(scope, json.RawMessage(" [ ] ")); err != nil {
		t.Fatal(err)
	}
	mustNotExist(t, s.originsFile())
}
