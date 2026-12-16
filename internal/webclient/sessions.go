package webclient

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"douyin/internal/core"
)

const (
	pairLifetime   = 10 * time.Minute
	deviceLifetime = 365 * 24 * time.Hour
	sessionsFile   = "sessions.json"
	pairFile       = "pair.json"
)

// Keep gateway credentials outside Douyin/, the profile exchanged with
// companions. Neither a cookie nor a pairing code is recoverable from disk.
func privateDir(data string) (string, error) {
	if strings.TrimSpace(data) == "" {
		return "", errors.New("missing gateway data directory")
	}
	dir := filepath.Join(data, ".web-gateway")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	st, err := os.Lstat(dir)
	if err != nil || !st.IsDir() {
		return "", errors.New("invalid gateway directory")
	}
	return dir, os.Chmod(dir, 0700)
}

// NewPersistent restores ordinary and paired sessions for the web command.
// The in-memory New handler does not accept pairing codes.
func NewPersistent(info core.Info, password, data string) (http.Handler, error) {
	return NewPersistentWithTikTok(info, password, data, nil)
}

func NewPersistentWithTikTok(info core.Info, password, data string, verify TikTokBrowserFunc) (http.Handler, error) {
	if strings.TrimSpace(password) == "" {
		return New(info, password), nil
	}
	dir, err := privateDir(data)
	if err != nil {
		return nil, err
	}
	s := &sessions{password: password, dir: dir, expires: make(map[string]time.Time), tiktokBrowser: verify}
	b, err := os.ReadFile(filepath.Join(dir, sessionsFile))
	if err == nil {
		if json.Unmarshal(b, &s.expires) != nil || s.expires == nil {
			return nil, errors.New("invalid gateway session store")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return s.handler(info), nil
}

// A different gateway password changes every lookup key. A database copy
// contains no usable bearer credentials or standalone password verifier.
func (s *sessions) digest(kind, secret string) string {
	mac := hmac.New(sha256.New, []byte(s.password))
	io.WriteString(mac, kind+"\x00"+secret)
	return hex.EncodeToString(mac.Sum(nil))
}

func writePrivate(path string, v any) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(v)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// update commits the new snapshot before publishing it. Caller holds s.mu.
func (s *sessions) update(key string, expiry time.Time) error {
	next := maps.Clone(s.expires)
	now := time.Now()
	maps.DeleteFunc(next, func(_ string, until time.Time) bool { return !now.Before(until) })
	if expiry.IsZero() {
		delete(next, key)
	} else {
		next[key] = expiry
	}
	if s.dir != "" {
		if err := writePrivate(filepath.Join(s.dir, sessionsFile), next); err != nil {
			return err
		}
	}
	s.expires = next
	return nil
}

func (s *sessions) issue(w http.ResponseWriter, r *http.Request, ttl time.Duration) {
	id := rand.Text()
	s.mu.Lock()
	err := s.update(s.digest("session", id), time.Now().Add(ttl))
	s.mu.Unlock()
	if err != nil {
		http.Error(w, "无法保存会话，请重试", http.StatusInternalServerError)
		return
	}
	setSession(w, r, id, int(ttl.Seconds()))
	w.WriteHeader(http.StatusNoContent)
}

type pairing struct {
	Digest  string    `json:"digest"`
	Expires time.Time `json:"expires"`
}

// GeneratePairCode is only called by the container's --pair command. Publishing
// a new digest immediately supersedes the previous one. A distinct marker per
// digest lets a redeemer consume that exact code atomically, even if the CLI
// rotates the active code during redemption.
func GeneratePairCode(data, password string) (string, error) {
	if strings.TrimSpace(password) == "" {
		return "", errors.New("pairing requires MYDOUYIN_WEB_PASSWORD")
	}
	dir, err := privateDir(data)
	if err != nil {
		return "", err
	}
	var raw [10]byte
	rand.Read(raw[:])
	code := base32.StdEncoding.EncodeToString(raw[:])
	digest := (&sessions{password: password}).digest("pair", code)
	path := filepath.Join(dir, pairFile)
	var old pairing
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &old)
	}
	if err := writePrivate(path, pairing{digest, time.Now().Add(pairLifetime)}); err != nil {
		return "", err
	}
	if _, err := hex.DecodeString(old.Digest); err == nil && len(old.Digest) == sha256.Size*2 && old.Digest != digest {
		os.Remove(filepath.Join(dir, old.Digest+".used"))
	}
	return code, nil
}

func (s *sessions) redeem(code string) bool {
	code = strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(code)))
	if len(code) != 16 {
		return false
	}
	if b, err := base32.StdEncoding.DecodeString(code); err != nil || len(b) != 10 {
		return false
	}
	path := filepath.Join(s.dir, pairFile)
	b, err := os.ReadFile(path)
	var active pairing
	if err != nil || json.Unmarshal(b, &active) != nil || !time.Now().Before(active.Expires) {
		return false
	}
	digest := s.digest("pair", code)
	if !hmac.Equal([]byte(active.Digest), []byte(digest)) {
		return false
	}
	// The claim must remain exclusive across both goroutines and restarts.
	// Windows can report success for overlapping deletions of one file.
	claim := filepath.Join(s.dir, digest+".used")
	f, err := os.OpenFile(claim, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return false
	}
	if errors.Join(f.Sync(), f.Close()) != nil {
		return false
	}
	// Rotation may have retired this code and removed its marker while
	// the request was in flight. Recheck the current code after claiming.
	current, err := os.ReadFile(path)
	if err != nil || !hmac.Equal(current, b) || !time.Now().Before(active.Expires) {
		return false
	}
	return true
}

func (s *sessions) pair(w http.ResponseWriter, r *http.Request) {
	if s.dir == "" || strings.TrimSpace(s.password) == "" ||
		(r.TLS == nil && r.Header.Get("X-Forwarded-Proto") != "https") ||
		!strings.EqualFold(r.Header.Get("Origin"), "https://"+r.Host) {
		http.Error(w, "授权需要 HTTPS、同源请求和受保护的服务器", http.StatusForbidden)
		return
	}
	if ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); ct != "application/json" {
		http.Error(w, "请求格式错误", http.StatusUnsupportedMediaType)
		return
	}
	var body struct{ Code string }
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	dec.DisallowUnknownFields()
	if dec.Decode(&body) != nil || dec.Decode(new(any)) != io.EOF || !s.redeem(body.Code) {
		http.Error(w, "授权码无效或已过期", http.StatusUnauthorized)
		return
	}
	s.issue(w, r, deviceLifetime)
}
