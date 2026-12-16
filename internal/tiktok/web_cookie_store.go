package tiktok

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"douyin/internal/dy"
)

// WebCookieStore belongs to one web server. Its key and file format are
// separate from both the desktop DPAPI profile and the PandaLive store.
type WebCookieStore struct {
	mu    sync.Mutex
	paths cookiePaths
	aead  cipher.AEAD
}

const webCookieContext = "MyDouyin.Web.TikTok.v1"

// OpenWebCookieStore runs before serving requests, including on cold starts
// where no one opens TikTok. A missing key must never downgrade an already
// protected installation to a plain JSON session.
func OpenWebCookieStore(data, keyFile string) (*WebCookieStore, error) {
	dir := filepath.Join(data, "TikTok")
	sealed := filepath.Join(dir, "cookies.web.sealed")
	legacy := filepath.Join(dir, "cookies.json")
	if keyFile == "" {
		if _, err := os.Lstat(sealed); errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, ErrCookieStore
	}
	master, err := os.ReadFile(keyFile)
	if err != nil {
		return nil, ErrCookieStore
	}
	if len(master) != 32 {
		master, err = hex.DecodeString(string(bytes.TrimSpace(master)))
	}
	if err != nil || len(master) != 32 {
		return nil, ErrCookieStore
	}
	key, err := hkdf.Key(sha256.New, master, nil, webCookieContext, 32)
	clear(master)
	if err != nil {
		return nil, ErrCookieStore
	}
	block, err := aes.NewCipher(key)
	clear(key)
	if err != nil {
		return nil, ErrCookieStore
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, ErrCookieStore
	}
	s := &WebCookieStore{aead: aead, paths: cookiePaths{dir: dir, protected: sealed, protectedTmp: sealed + ".tmp", legacy: legacy, legacyTmp: legacy + ".tmp"}}
	if err = s.migrate(); err != nil {
		return nil, ErrCookieStore
	}
	return s, nil
}

func (s *WebCookieStore) Protect(raw []byte) ([]byte, error) {
	return s.aead.Seal(nil, nil, raw, []byte(webCookieContext)), nil
}
func (s *WebCookieStore) Unprotect(raw []byte) ([]byte, error) {
	return s.aead.Open(nil, nil, raw, []byte(webCookieContext))
}

func (s *WebCookieStore) migrate() error {
	sealed, err := s.read()
	exists := err == nil
	if !exists && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	raw, err := os.ReadFile(s.paths.legacy)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var cs []dy.Cookie
	if json.Unmarshal(raw, &cs) != nil {
		return ErrCookieStore
	}
	canonical, err := json.Marshal(cs)
	if err != nil {
		return err
	}
	if exists {
		// A crash may leave the verified copy and the original side by side.
		// A different legacy account must not be silently discarded.
		if !bytes.Equal(canonical, sealed) {
			return ErrCookieStore
		}
		return os.Remove(s.paths.legacy)
	}
	return migrateLegacyCookies(s, s.paths, canonical)
}

func (s *WebCookieStore) read() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := os.ReadFile(s.paths.protected)
	if errors.Is(err, os.ErrNotExist) {
		return nil, os.ErrNotExist
	}
	if err != nil {
		return nil, ErrCookieStore
	}
	raw, err := s.Unprotect(b)
	var cs []dy.Cookie
	if err != nil || json.Unmarshal(raw, &cs) != nil {
		return nil, ErrCookieStore
	}
	return raw, nil
}

func (s *WebCookieStore) save(raw []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sealed, err := s.Protect(raw)
	if err != nil || writeFileAtomic(s.paths.protected, s.paths.protectedTmp, sealed) != nil {
		return ErrCookieStore
	}
	return nil
}

func (s *WebCookieStore) logout() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, file := range []string{s.paths.protected, s.paths.protectedTmp} {
		if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
			return ErrCookieStore
		}
	}
	return nil
}

// CookiesJSON provides seeds only in memory for the server's browser.
func (s *WebCookieStore) CookiesJSON() ([]byte, error) { return s.read() }

func (s *WebCookieStore) HasSavedLogin() bool {
	_, err := os.Stat(s.paths.protected)
	return err == nil
}
