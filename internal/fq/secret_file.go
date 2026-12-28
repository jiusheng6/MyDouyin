// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

package fq

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"

	"douyin/internal/atomicfile"
)

// FileSecretStore persists SecretStore entries in a 0600 JSON file using
// atomic temp-file writes, for runtimes without an OS keychain (e.g. TV core).
type FileSecretStore struct {
	mu   sync.RWMutex
	path string
}

// NewFileSecretStore returns a FileSecretStore backed by path.
func NewFileSecretStore(path string) *FileSecretStore {
	return &FileSecretStore{path: strings.TrimSpace(path)}
}

// EncodeFileSecret encodes a single key/value pair in FileSecretStore's on-disk
// JSON format so desktop companion exports match what TV reads.
func EncodeFileSecret(key, val string) ([]byte, error) {
	if strings.TrimSpace(key) == "" {
		return nil, errors.New("fq: empty secret key")
	}
	return json.Marshal(map[string]string{key: val})
}

func (f *FileSecretStore) readMapLocked() (map[string]string, error) {
	if f.path == "" {
		return nil, ErrSecretNotFound
	}
	raw, err := os.ReadFile(f.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrSecretNotFound
		}
		return nil, fmt.Errorf("fq: read secret file: %w", err)
	}
	if strings.TrimSpace(string(raw)) == "" {
		return nil, ErrSecretNotFound
	}
	var m map[string]string
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("fq: parse secret file: %w", err)
	}
	if m == nil {
		return nil, ErrSecretNotFound
	}
	return m, nil
}

func (f *FileSecretStore) Get(key string) (string, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	m, err := f.readMapLocked()
	if err != nil {
		return "", err
	}
	v, ok := m[key]
	if !ok {
		return "", ErrSecretNotFound
	}
	return v, nil
}

func (f *FileSecretStore) Set(key, val string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.path == "" {
		return errors.New("fq: secret file path is empty")
	}
	m, err := f.readMapLocked()
	if err != nil {
		// Overwrite missing or corrupt file with a fresh map so re-login can recover.
		m = make(map[string]string)
	}
	m[key] = val
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return atomicfile.Write(f.path, data, 0o600)
}

func (f *FileSecretStore) Delete(key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.path == "" {
		return nil
	}
	m, err := f.readMapLocked()
	if err != nil {
		if errors.Is(err, ErrSecretNotFound) {
			return nil
		}
		// Remove corrupt file on explicit logout/delete.
		if remErr := os.Remove(f.path); remErr != nil && !errors.Is(remErr, os.ErrNotExist) {
			return remErr
		}
		return nil
	}
	delete(m, key)
	if len(m) == 0 {
		if err := os.Remove(f.path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return atomicfile.Write(f.path, data, 0o600)
}
