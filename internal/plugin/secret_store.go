package plugin

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"douyin/internal/securestore"
)

const minRedactSecretLen = 3

// secretStore is a thread-safe credential store persisted at
// <ProfileDir>/<pluginId>-secrets.json with 0600 permissions, or kept in
// memory when profileDir is empty. Disk reads are deferred until first use.
type secretStore struct {
	mu         sync.Mutex
	fileName   string
	profileDir string
	loaded     bool
	values     map[string]string
}

func newSecretStore(pluginID, profileDir string) *secretStore {
	id := strings.TrimSpace(pluginID)
	fileName := ""
	if id != "" {
		fileName = id + "-secrets.json"
	}
	return &secretStore{
		fileName:   fileName,
		profileDir: strings.TrimSpace(profileDir),
	}
}

func (s *secretStore) reconfigure(profileDir string) {
	if s == nil {
		return
	}
	newDir := strings.TrimSpace(profileDir)
	s.mu.Lock()
	if newDir != s.profileDir {
		s.profileDir = newDir
		s.loaded = false
		s.values = nil
	}
	s.mu.Unlock()
}

func (s *secretStore) ensureLoadedLocked() {
	if s.loaded {
		return
	}
	s.loaded = true
	s.values = map[string]string{}
	if s.profileDir == "" || s.fileName == "" {
		return
	}
	raw, err := securestore.ReadFile(filepath.Join(s.profileDir, s.fileName))
	if err != nil {
		return
	}
	var disk map[string]string
	if json.Unmarshal(raw, &disk) != nil {
		return
	}
	for k, v := range disk {
		if k != "" && v != "" {
			s.values[k] = v
		}
	}
}

func (s *secretStore) saveLocked() error {
	if s.profileDir == "" || s.fileName == "" {
		return nil
	}
	path := filepath.Join(s.profileDir, s.fileName)
	if len(s.values) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	raw, err := json.MarshalIndent(s.values, "", "  ")
	if err != nil {
		return err
	}
	return securestore.WriteFile(path, raw)
}

func (s *secretStore) get(key string) (string, bool) {
	if s == nil || key == "" {
		return "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked()
	v, ok := s.values[key]
	if !ok || v == "" {
		return "", false
	}
	return strings.Clone(v), true
}

func (s *secretStore) set(key, val string) error {
	if s == nil || key == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked()
	if val == "" {
		if _, exists := s.values[key]; !exists {
			return nil
		}
		delete(s.values, key)
		return s.saveLocked()
	}
	if cur, exists := s.values[key]; exists && cur == val {
		return nil
	}
	s.values[strings.Clone(key)] = strings.Clone(val)
	return s.saveLocked()
}

func (s *secretStore) delete(key string) error {
	if s == nil || key == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked()
	if _, exists := s.values[key]; !exists {
		return nil
	}
	delete(s.values, key)
	return s.saveLocked()
}

func (s *secretStore) scrub(text string) string {
	if s == nil || text == "" {
		return text
	}
	s.mu.Lock()
	s.ensureLoadedLocked()
	var tokens []string
	for _, v := range s.values {
		if len(v) < minRedactSecretLen {
			continue
		}
		tokens = append(tokens, v)
		if esc := url.QueryEscape(v); esc != v && len(esc) >= minRedactSecretLen {
			tokens = append(tokens, esc)
		}
	}
	s.mu.Unlock()

	if len(tokens) == 0 {
		return text
	}
	// Replace longer secrets first so a shorter substring secret cannot leave a
	// recognizable suffix of a longer secret unredacted.
	slices.SortFunc(tokens, func(a, b string) int {
		if len(a) != len(b) {
			return len(b) - len(a)
		}
		return strings.Compare(a, b)
	})
	out := text
	for _, tok := range tokens {
		if strings.Contains(out, tok) {
			out = strings.ReplaceAll(out, tok, "[REDACTED]")
		}
	}
	return out
}

type secretScrubber interface {
	scrubSecrets(text string) string
}

// ScrubSecrets replaces any stored secret values (length >= 3) belonging to
// inst with "[REDACTED]" so diagnostics, errors, and logs cannot leak secrets.
func ScrubSecrets(inst Instance, text string) string {
	if inst == nil || text == "" {
		return text
	}
	if sc, ok := inst.(secretScrubber); ok {
		return sc.scrubSecrets(text)
	}
	return text
}
