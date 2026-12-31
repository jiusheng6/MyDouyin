package tiktok

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"douyin/internal/dy"
	"douyin/internal/securestore"
)

// ErrCookieStore marks failures encrypting, decrypting, migrating, or writing
// protected TikTok cookies.
var ErrCookieStore = errors.New("tiktok: cookie storage failed")

// CookieProtector seals and unseals persisted TikTok cookie JSON payloads.
// On Windows, defaultCookieProtector uses per-user DPAPI so plaintext
// cookies.json and .tmp files are never written to disk.
type CookieProtector = securestore.Sealer

var (
	cookieProtectorMu         sync.RWMutex
	cookieProtectorOverride   CookieProtector
	cookieProtectorOverridden bool
)

// SetDefaultCookieProtectorForTest overrides the package default CookieProtector
// and returns a function that restores the previous setting.
func SetDefaultCookieProtectorForTest(p CookieProtector) func() {
	cookieProtectorMu.Lock()
	prev := cookieProtectorOverride
	prevSet := cookieProtectorOverridden
	cookieProtectorOverride = p
	cookieProtectorOverridden = true
	cookieProtectorMu.Unlock()
	return func() {
		cookieProtectorMu.Lock()
		cookieProtectorOverride = prev
		cookieProtectorOverridden = prevSet
		cookieProtectorMu.Unlock()
	}
}

func activeCookieProtector() CookieProtector {
	cookieProtectorMu.RLock()
	overridden := cookieProtectorOverridden
	override := cookieProtectorOverride
	cookieProtectorMu.RUnlock()
	if overridden {
		return override
	}
	return defaultCookieProtector()
}

type cookiePaths struct {
	dir          string
	protected    string
	protectedTmp string
	legacy       string
	legacyTmp    string
}

func resolveCookiePaths() (cookiePaths, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return cookiePaths{}, err
	}
	ttDir := filepath.Join(dir, "TikTok")
	return cookiePaths{
		dir:          ttDir,
		protected:    filepath.Join(ttDir, "cookies.dpapi"),
		protectedTmp: filepath.Join(ttDir, "cookies.dpapi.tmp"),
		legacy:       filepath.Join(ttDir, "cookies.json"),
		legacyTmp:    filepath.Join(ttDir, "cookies.json.tmp"),
	}, nil
}

func writeFileAtomic(path, tmpPath string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(tmpPath, data, 0o600); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func savePersistedCookies(p CookieProtector, plain []byte) error {
	paths, err := resolveCookiePaths()
	if err != nil {
		return err
	}
	if p == nil {
		return securestore.WriteFile(paths.legacy, plain)
	}
	sealed, err := p.Protect(plain)
	if err != nil {
		return fmt.Errorf("%w: protect: %w", ErrCookieStore, err)
	}
	if len(sealed) == 0 {
		return fmt.Errorf("%w: protect: empty ciphertext", ErrCookieStore)
	}
	if err := writeFileAtomic(paths.protected, paths.protectedTmp, sealed); err != nil {
		return fmt.Errorf("%w: write: %w", ErrCookieStore, err)
	}
	_ = os.Remove(paths.legacy)
	_ = os.Remove(paths.legacyTmp)
	return nil
}

func loadPersistedCookies(p CookieProtector, allowMigrate bool) ([]dy.Cookie, []byte, error) {
	paths, err := resolveCookiePaths()
	if err != nil {
		return nil, nil, err
	}
	if p == nil {
		raw, err := securestore.ReadFile(paths.legacy)
		if err != nil {
			return nil, nil, err
		}
		var cs []dy.Cookie
		if err := json.Unmarshal(raw, &cs); err != nil {
			return nil, nil, err
		}
		return cs, raw, nil
	}

	sealed, err := os.ReadFile(paths.protected)
	if err == nil {
		plain, err := p.Unprotect(sealed)
		if err != nil {
			return nil, nil, fmt.Errorf("%w: unprotect: %w", ErrCookieStore, err)
		}
		var cs []dy.Cookie
		if err := json.Unmarshal(plain, &cs); err != nil {
			return nil, nil, fmt.Errorf("%w: decode: %w", ErrCookieStore, err)
		}
		if allowMigrate {
			// Finish cleaning up legacy plaintext if an earlier migration crashed after rename.
			_ = os.Remove(paths.legacy)
			_ = os.Remove(paths.legacyTmp)
			_ = os.Remove(paths.protectedTmp)
		}
		return cs, plain, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, nil, fmt.Errorf("%w: read: %w", ErrCookieStore, err)
	}

	raw, err := securestore.ReadFile(paths.legacy)
	if err != nil {
		return nil, nil, err
	}
	var cs []dy.Cookie
	if err := json.Unmarshal(raw, &cs); err != nil {
		return nil, nil, fmt.Errorf("%w: decode legacy: %w", ErrCookieStore, err)
	}
	canonical, err := json.Marshal(cs)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: encode legacy: %w", ErrCookieStore, err)
	}
	if !allowMigrate {
		return cs, canonical, nil
	}
	if err := migrateLegacyCookies(p, paths, canonical); err != nil {
		return nil, nil, err
	}
	return cs, canonical, nil
}

func migrateLegacyCookies(p CookieProtector, paths cookiePaths, canonical []byte) error {
	sealed, err := p.Protect(canonical)
	if err != nil {
		return fmt.Errorf("%w: migrate protect: %w", ErrCookieStore, err)
	}
	if len(sealed) == 0 {
		return fmt.Errorf("%w: migrate protect: empty ciphertext", ErrCookieStore)
	}
	if err := writeFileAtomic(paths.protected, paths.protectedTmp, sealed); err != nil {
		return fmt.Errorf("%w: migrate write: %w", ErrCookieStore, err)
	}
	diskSealed, err := os.ReadFile(paths.protected)
	if err != nil {
		_ = os.Remove(paths.protected)
		return fmt.Errorf("%w: migrate verify read: %w", ErrCookieStore, err)
	}
	verifiedPlain, err := p.Unprotect(diskSealed)
	if err != nil {
		_ = os.Remove(paths.protected)
		return fmt.Errorf("%w: migrate verify unprotect: %w", ErrCookieStore, err)
	}
	var verifiedCS []dy.Cookie
	if err := json.Unmarshal(verifiedPlain, &verifiedCS); err != nil || !bytes.Equal(verifiedPlain, canonical) {
		_ = os.Remove(paths.protected)
		return fmt.Errorf("%w: migrate verify mismatch", ErrCookieStore)
	}
	if err := os.Remove(paths.legacy); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%w: migrate remove legacy: %w", ErrCookieStore, err)
	}
	_ = os.Remove(paths.legacyTmp)
	return nil
}

func removeAllCookieFiles() error {
	paths, err := resolveCookiePaths()
	if err != nil {
		return err
	}
	var firstErr error
	for _, p := range []string{paths.protected, paths.protectedTmp, paths.legacy, paths.legacyTmp} {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// ExportPersistedCookiesJSON returns persisted TikTok cookies as JSON bytes for
// end-to-end encrypted Companion export to a paired TV. When protected storage
// is active, it decrypts cookies.dpapi in memory without writing plaintext
// cookies.json to disk.
func ExportPersistedCookiesJSON() ([]byte, error) {
	_, raw, err := loadPersistedCookies(activeCookieProtector(), false)
	if err != nil {
		return nil, err
	}
	return raw, nil
}
