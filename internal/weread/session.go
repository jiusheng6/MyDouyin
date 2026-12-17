// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

package weread

import (
	"encoding/json"
	"os"
	"path/filepath"
)

func (c *Client) loadSession() error {
	data, err := os.ReadFile(c.profilePath)
	if err != nil {
		return err
	}
	var s Session
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	c.mu.Lock()
	c.session = &s
	if s.GuestToken != "" {
		c.guestTok = s.GuestToken
	}
	c.mu.Unlock()
	return nil
}

func (c *Client) saveSession() error {
	if c.profilePath == "" {
		return nil
	}
	c.mu.Lock()
	data, err := json.MarshalIndent(c.session, "", "  ")
	c.mu.Unlock()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(c.profilePath), 0o755); err != nil {
		return err
	}
	tmp := c.profilePath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, c.profilePath)
}
