package tiktok

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"douyin/internal/dy"
)

const (
	browserScopeContext   = "MyDouyin.Web.TikTok.BrowserScope.v1"
	browserOriginsContext = "MyDouyin.Web.TikTok.Origins.v1:"
	maxBrowserOrigins     = 5 << 20
)

// Scope is stable across restarts, cookie reordering, expiry renewals and
// changes to non-login data. Never return the session values in a scope.
func (s *WebCookieStore) loginScope(cs []dy.Cookie) string {
	now := time.Now().Unix()
	var fields []string
	root := false
	for _, c := range cs {
		if c.Name != "sessionid" && c.Name != "sessionid_ss" && c.Name != "sid_tt" {
			continue
		}
		if c.Value == "" || c.Expires > 0 && c.Expires <= now {
			continue
		}
		domain := strings.TrimPrefix(strings.ToLower(c.Domain), ".")
		if domain == "" {
			domain = "tiktok.com"
		}
		if domain != "tiktok.com" && domain != "www.tiktok.com" {
			continue
		}
		path := c.Path
		if path == "" {
			path = "/"
		}
		root = root || path == "/"
		field, _ := json.Marshal([4]string{c.Name, domain, path, c.Value})
		fields = append(fields, string(field))
	}
	if !root {
		return ""
	}
	slices.Sort(fields)
	mac := hmac.New(sha256.New, s.scopeKey)
	for _, field := range fields {
		mac.Write([]byte(field))
	}
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *WebCookieStore) savedScopeLocked() (string, error) {
	_, cs, err := s.readLocked()
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return s.loginScope(cs), nil
}

// BrowserScope checks the exact login supplied to Chromium against the
// authoritative server store. Guest requests never restore a profile.
func (s *WebCookieStore) BrowserScope(cs []dy.Cookie) (string, error) {
	if s == nil {
		return "", nil
	}
	scope := s.loginScope(cs)
	if scope == "" {
		return "", nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if saved, err := s.savedScopeLocked(); err != nil || saved != scope {
		return "", ErrCookieStore
	}
	return scope, nil
}

func (s *WebCookieStore) originsFile() string {
	return filepath.Join(s.paths.dir, "browser.web.sealed")
}

func (s *WebCookieStore) clearOriginsLocked() error {
	path := s.originsFile()
	for _, p := range []string{path, path + ".tmp"} {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return ErrCookieStore
		}
	}
	return nil
}

// Persist only Playwright's origins array, never a second cookie jar.
// IndexedDB values are opaque. Only the site's single origin can be restored.
func validBrowserOrigins(raw json.RawMessage) bool {
	var entries []map[string]json.RawMessage
	if len(raw) > maxBrowserOrigins || json.Unmarshal(raw, &entries) != nil || entries == nil || len(entries) > 1 {
		return false
	}
	for _, entry := range entries {
		var origin string
		if json.Unmarshal(entry["origin"], &origin) != nil || origin != "https://www.tiktok.com" {
			return false
		}
		for key, value := range entry {
			switch key {
			case "origin":
			case "localStorage", "indexedDB":
				if len(value) == 0 || value[0] != '[' {
					return false
				}
			default:
				return false
			}
		}
	}
	return true
}

// BrowserOrigins returns nil for a new session. An unreadable snapshot must
// not trigger deletion, import, or replacement of the separate authorization.
func (s *WebCookieStore) BrowserOrigins(scope string) (json.RawMessage, error) {
	if s == nil || scope == "" {
		return nil, ErrCookieStore
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if saved, err := s.savedScopeLocked(); err != nil || saved != scope {
		return nil, ErrCookieStore
	}
	path := s.originsFile()
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > int64(maxBrowserOrigins+s.aead.Overhead()) {
		return nil, ErrCookieStore
	}
	sealed, err := os.ReadFile(path)
	if err != nil {
		return nil, ErrCookieStore
	}
	raw, err := s.aead.Open(nil, nil, sealed, []byte(browserOriginsContext+scope))
	if err != nil || !validBrowserOrigins(raw) {
		return nil, ErrCookieStore
	}
	return raw, nil
}

// SaveBrowserOrigins rejects late replies from an old Chromium page after a
// logout or a different login. Check and write under the same cookie lock.
func (s *WebCookieStore) SaveBrowserOrigins(scope string, origins json.RawMessage) error {
	if s == nil || scope == "" || !validBrowserOrigins(origins) {
		return ErrCookieStore
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if saved, err := s.savedScopeLocked(); err != nil || saved != scope {
		return ErrCookieStore
	}
	array := bytes.TrimSpace(origins)
	if len(bytes.TrimSpace(array[1:len(array)-1])) == 0 {
		return s.clearOriginsLocked()
	}
	path := s.originsFile()
	sealed := s.aead.Seal(nil, nil, origins, []byte(browserOriginsContext+scope))
	if err := os.Remove(path + ".tmp"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return ErrCookieStore
	}
	if writeFileAtomic(path, path+".tmp", sealed) != nil {
		return ErrCookieStore
	}
	return nil
}
