package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"

	"douyin/internal/securestore"
)

// sealPandaLogins stands in for this computer's key, which tests never ask for.
// Windows seals this login with DPAPI in any case.
func sealPandaLogins(t *testing.T) {
	t.Helper()
	securestore.Use(securestore.NewKey(func() ([]byte, error) { return bytes.Repeat([]byte{7}, securestore.KeySize), nil }))
	t.Cleanup(func() { securestore.Use(nil) })
}

func TestPandaLoginStorageRoundTrip(t *testing.T) {
	sealPandaLogins(t)
	dir := filepath.Join(t.TempDir(), "account")
	path := filepath.Join(dir, pandaLoginFile)
	if _, err := loadPandaLogin(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing login: %v", err)
	}
	if err := removePandaLogin(path); err != nil {
		t.Fatal(err)
	}

	session := &http.Cookie{Name: "sessKey", Value: "synthetic-session-token", Domain: ".pandalive.co.kr", Path: "/", Secure: true, HttpOnly: true}
	expiry := time.Now().UTC().Add(time.Hour)
	api := &http.Cookie{Name: "apiKey", Value: "synthetic-api-token", Domain: "api.pandalive.co.kr", Path: "/v1", Expires: expiry, Secure: true, SameSite: http.SameSiteStrictMode}
	if err := savePandaLogin(path, []*http.Cookie{session, api}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) == 0 || json.Valid(data) || bytes.Contains(data, []byte(session.Value)) || bytes.Contains(data, []byte(api.Value)) {
		t.Fatal("expected only ciphertext on disk")
	}
	got, err := loadPandaLogin(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []*http.Cookie{session, api}) {
		t.Fatal("session or persistent cookie lost its value, scope or expiry")
	}

	if err := savePandaLogin(path, []*http.Cookie{api}); err != nil {
		t.Fatal(err)
	}
	if err := savePandaLogin(path, nil); err == nil {
		t.Fatal("empty login replaced a valid file")
	}
	got, err = loadPandaLogin(path)
	if err != nil || len(got) != 1 || got[0].Name != api.Name {
		t.Fatalf("failed to replace previous login: %v", err)
	}
	for range 2 {
		if err := removePandaLogin(path); err != nil {
			t.Fatal(err)
		}
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatalf("unexpected files after removal: %v", err)
	}
}

func TestPandaLoginStorageScopeAndExpiry(t *testing.T) {
	const domain = ".pandalive.co.kr"
	now := time.Now().UTC()
	valid := &http.Cookie{Name: "session", Value: "mock", Domain: domain, MaxAge: 120, Raw: "unused", Unparsed: []string{"unused"}}
	cookies := []*http.Cookie{
		valid, nil,
		{Name: "www", Value: "mock", Domain: "www.pandalive.co.kr"},
		{Name: "apex", Value: "mock", Domain: "pandalive.co.kr"},
		{Name: "foreign", Value: "mock", Domain: ".pandalive.co.kr.example.org"},
		{Name: "hostOnly", Value: "mock"},
		{Name: "invalid name", Value: "mock", Domain: domain},
		{Name: "empty", Domain: domain},
		{Name: "deleted", Value: "mock", Domain: domain, MaxAge: -1},
		{Name: "expired", Value: "mock", Domain: domain, Expires: now},
	}
	got := pandaStoredCookies(cookies, now)
	if len(got) != 1 || got[0].Name != valid.Name || got[0].Raw != "" || len(got[0].Unparsed) != 0 {
		t.Fatal("unexpected cookies or raw headers preserved")
	}
	if valid.MaxAge != 120 || got[0].MaxAge != 0 || !got[0].Expires.Equal(now.Add(2*time.Minute)) {
		t.Fatal("Max-Age was not converted to an absolute expiry on a copy")
	}
	if len(pandaStoredCookies(got, now.Add(2*time.Minute))) != 0 {
		t.Fatal("restoring the login extended its expiry")
	}

	// A previously saved cookie may have expired by the time the app restarts.
	plain, err := json.Marshal(cookies[1:])
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), pandaLoginFile)
	if err := writePandaLoginFile(path, plain); err != nil {
		t.Fatal(err)
	}
	if restored, err := loadPandaLogin(path); err != nil || len(restored) != 0 {
		t.Fatalf("restored invalid cookies: %v", err)
	}
}

func TestPandaLoginStorageRejectsCorruption(t *testing.T) {
	sealPandaLogins(t)
	path := filepath.Join(t.TempDir(), pandaLoginFile)
	if err := savePandaLogin(path, []*http.Cookie{{Name: "session", Value: "mock", Domain: ".pandalive.co.kr"}}); err != nil {
		t.Fatal(err)
	}
	sealed, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sealed[len(sealed)-1] ^= 1
	for _, data := range [][]byte{sealed, nil, []byte("[]"), make([]byte, 1<<20+1)} {
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		if cookies, err := loadPandaLogin(path); len(cookies) != 0 || err == nil && string(data) != "[]" {
			t.Fatal("accepted damaged, empty or oversized login file")
		}
	}
}

// Linux has no key of its own. The login is then kept as every other login
// there is, readable by this user only.
func TestPandaLoginStorageWithoutAKey(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("DPAPI is always there")
	}
	path := filepath.Join(t.TempDir(), pandaLoginFile)
	if err := savePandaLogin(path, []*http.Cookie{{Name: "session", Value: "mock", Domain: ".pandalive.co.kr"}}); err != nil {
		t.Fatal(err)
	}
	if got, err := loadPandaLogin(path); err != nil || len(got) != 1 {
		t.Fatalf("login lost: %v", err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v, %v", info.Mode(), err)
	}
}
