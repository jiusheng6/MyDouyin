package yt

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

const webPlaybackFilename = "youtube-web-playback.json"

// Client.mu protects both the active login and its web playback choice.
// A later enable or disable supersedes an outstanding verification.
type webPlaybackState struct {
	revision   uint64
	sessionGen uint64
	activeID   string
	channelID  string
	enabled    bool
}

func (s webPlaybackState) matches(id string, gen uint64) bool {
	return s.enabled && s.activeID == id && s.sessionGen == gen
}

// The web sign-in stays in the browser profile. Only the opt-in and its
// account binding survive a restart.
type webPlaybackFile struct {
	AccountHash string `json:"accountHash"`
	ChannelID   string `json:"channelId,omitempty"`
}

func webPlaybackHash(id string) string {
	// An empty id binds a web-only sign-in to the signed-out TV session.
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:])
}

func (c *Client) webPlaybackPath() string {
	if strings.TrimSpace(c.cfg.ProfileDir) == "" {
		return ""
	}
	return filepath.Join(c.cfg.ProfileDir, webPlaybackFilename)
}

// Called by New after the saved session has determined activeID. Loading
// this preference never calls into the web view.
func (c *Client) loadWebPlayback() {
	path := c.webPlaybackPath()
	if path == "" || c.cfg.WebCookies == nil || !c.cfg.RequireWebConsent {
		return
	}
	b, err := os.ReadFile(path)
	var saved webPlaybackFile
	if err != nil || json.Unmarshal(b, &saved) != nil || saved.AccountHash != webPlaybackHash(c.activeID) {
		return
	}
	c.webPlayback = webPlaybackState{enabled: true, activeID: c.activeID, sessionGen: c.sessionGen, channelID: saved.ChannelID}
}

// WebPlaybackEnabled reports consent. The web session can still expire.
func (c *Client) WebPlaybackEnabled() bool {
	enabled, _, _ := c.webPlaybackChoice()
	return enabled
}

func (c *Client) webPlaybackChoice() (enabled bool, channelID string, revision uint64) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	s := c.webPlayback
	if c.cfg.WebCookies == nil {
		return false, "", s.revision
	}
	// Callers that supply an already authorized cookie source opt in by default.
	if !c.cfg.RequireWebConsent && s.revision == 0 {
		return true, "", s.revision
	}
	if !s.matches(c.activeID, c.sessionGen) {
		return false, "", s.revision
	}
	return true, s.channelID, s.revision
}

// Called with Client.mu held. The generation also catches a switch away
// from the initiating account and back while the website was responding.
func (c *Client) checkWebPlaybackLocked(pending webPlaybackState) error {
	if c.webPlayback.revision != pending.revision {
		return context.Canceled
	}
	if c.activeID != pending.activeID || c.sessionGen != pending.sessionGen {
		return ErrNeedLogin
	}
	return nil
}

// EnableWebPlayback verifies the current browser sign-in without changing
// the TV OAuth session. WebCookies may synchronously call back into the UI.
func (c *Client) EnableWebPlayback(ctx context.Context) (Account, error) {
	if err := ctx.Err(); err != nil {
		return Account{}, err
	}
	if c.cfg.WebCookies == nil {
		return Account{}, ErrNeedLogin
	}
	c.mu.Lock()
	c.webPlayback.revision++
	pending := webPlaybackState{revision: c.webPlayback.revision, activeID: c.activeID, sessionGen: c.sessionGen}
	c.mu.Unlock()

	cookie := strings.TrimSpace(c.cfg.WebCookies())
	if err := ctx.Err(); err != nil {
		return Account{}, err
	}
	if cookie == "" {
		return Account{}, ErrNeedLogin
	}
	c.mu.RLock()
	err := c.checkWebPlaybackLocked(pending)
	c.mu.RUnlock()
	if err != nil {
		return Account{}, err
	}
	acc, err := c.verifyWebAccount(ctx, cookie, func() bool {
		c.mu.RLock()
		defer c.mu.RUnlock()
		return c.checkWebPlaybackLocked(pending) != nil
	})
	if err != nil {
		return Account{}, err
	}
	if err := ctx.Err(); err != nil {
		return Account{}, err
	}

	// Prepare a private file outside the client lock. Publish it only after
	// rechecking the request, in the same critical section as Disable.
	path := c.webPlaybackPath()
	var tmp string
	if path != "" {
		tmp, err = prepareWebPlayback(path, webPlaybackFile{AccountHash: webPlaybackHash(pending.activeID), ChannelID: acc.ChannelID})
		if err != nil {
			return Account{}, err
		}
		defer os.Remove(tmp)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return Account{}, err
	}
	if err := c.checkWebPlaybackLocked(pending); err != nil {
		return Account{}, err
	}
	if path != "" {
		if err := os.Rename(tmp, path); err != nil {
			return Account{}, err
		}
	}
	// Invalidate a Watch that began during verification of a replacement.
	pending.revision++
	pending.enabled, pending.channelID = true, acc.ChannelID
	c.webPlayback = pending
	return acc, nil
}

func prepareWebPlayback(path string, saved webPlaybackFile) (string, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, ".youtube-web-playback-*.tmp")
	if err != nil {
		return "", err
	}
	err = json.NewEncoder(f).Encode(saved)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// DisableWebPlayback also cancels the effect of any pending verification.
// Clear the in-memory permission even if removing the saved choice fails.
func (c *Client) DisableWebPlayback() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.disableWebPlaybackLocked()
}

func (c *Client) disableWebPlaybackLocked() error {
	c.webPlayback = webPlaybackState{revision: c.webPlayback.revision + 1}
	if path := c.webPlaybackPath(); path != "" {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// LogoutSync removes only the current TV login. A previously verified web
// account may continue on its own, but must never follow a switch to another
// TV account. Neither branch needs to read or clear any browser cookies.
func (c *Client) LogoutSync() error {
	c.mu.Lock()
	id, gen := c.activeID, c.sessionGen
	if id != accountID(c.session.OAuth) {
		// A replacement session hasn't been recorded by saveSession yet.
		c.mu.Unlock()
		return ErrNeedLogin
	}
	if id == "" {
		// Invalidate any pending device login without disturbing a website
		// session that already runs independently.
		c.replaceSessionLocked(persistedSession{})
		if c.webPlayback.matches(id, gen) {
			c.webPlayback.sessionGen = c.sessionGen
		}
		c.mu.Unlock()
		return nil
	}
	if len(c.accounts) > 1 {
		err := c.disableWebPlaybackLocked()
		c.mu.Unlock()
		if err != nil {
			return err
		}
		// Remove the original ID even if the active account changes.
		return c.RemoveAccount(id)
	}
	revision := c.webPlayback.revision
	c.mu.Unlock()
	return c.logoutLastSync(id, gen, revision)
}

func (c *Client) logoutLastSync(id string, gen, revision uint64) error {
	// Serialize with saveSession in the same lock order. A refresh that was
	// already writing must finish first, and a later save sees the sign-out.
	c.sessionSaveMu.Lock()
	defer c.sessionSaveMu.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	if gen != c.sessionGen || id != c.activeID || len(c.accounts) != 1 || c.accounts[0].ID != id {
		return ErrNeedLogin
	}
	s := c.webPlayback
	keep := s.revision == revision && s.matches(id, gen)
	path := c.webPlaybackPath()
	var tmp string
	if keep && path != "" {
		var err error
		tmp, err = prepareWebPlayback(path, webPlaybackFile{AccountHash: webPlaybackHash(""), ChannelID: s.channelID})
		if err != nil {
			return err
		}
		defer os.Remove(tmp)
	} else if !keep {
		// A stale web-only preference would match again after sign-out.
		if err := c.disableWebPlaybackLocked(); err != nil {
			return err
		}
	}
	// The session file is authoritative at startup. Remove it last, so a
	// failed TV logout can still be retried with the same account.
	if err := c.saveAccounts(savedAccountsFile{}); err != nil {
		return err
	}
	if session := c.sessionPath(); session != "" {
		if err := os.Remove(session); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	c.replaceSessionLocked(persistedSession{})
	c.accounts, c.activeID = nil, ""
	c.webPlayback = webPlaybackState{revision: s.revision + 1}
	if keep {
		if tmp != "" {
			if err := os.Rename(tmp, path); err != nil {
				return err
			}
		}
		c.webPlayback.enabled = true
		c.webPlayback.sessionGen = c.sessionGen
		c.webPlayback.channelID = s.channelID
	}
	return nil
}
