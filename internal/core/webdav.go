package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"douyin/internal/davsync"
	"douyin/internal/securestore"
	"douyin/internal/tvbox"
)

// The phone and TV trade their logins with the desktop through a WebDAV
// folder (#779): sealed with the account passphrase into
// davsync.AccountsName, beside the desktop's settings backup. MyTV's
// subscriptions go along in the desktop's own tvbox.BackupName (#1143).

const webdavTimeout = 40 * time.Second // PBKDF2 twice on a slow TV box and the server, inside the app's 45 s read timeout

// webdavHTTP goes direct: WebDAV folders are 坚果云 or a NAS on the LAN,
// not what the overseas proxy is for.
var webdavHTTP = &http.Client{}

// webdavConfig is the folder and its account, in <profileDir>/webdav.json
// as on the desktop, readable by this app only. The password and the
// passphrase go nowhere but to the server and the sealing.
type webdavConfig struct {
	URL        string `json:"url"`
	Dir        string `json:"dir,omitempty"`
	User       string `json:"user"`
	Password   string `json:"password"`
	Passphrase string `json:"passphrase,omitempty"`
	AutoSync   bool   `json:"autoSync,omitempty"`
}

// WebDAVView is GET and PUT /api/v1/webdav: the config, its secrets told
// only as set or not.
type WebDAVView struct {
	URL           string `json:"url"`
	Dir           string `json:"dir"`
	User          string `json:"user"`
	PasswordSet   bool   `json:"passwordSet"`
	PassphraseSet bool   `json:"passphraseSet"`
	AutoSync      bool   `json:"autoSync"`
	SyncedAt      int64  `json:"syncedAt"` // Unix ms of the last sync that went through, 0 for none
	SyncUp        int    `json:"syncUp"`   // what it sent
	SyncDown      int    `json:"syncDown"` // what it took in
	SyncError     string `json:"syncError"`
}

// WebDAVPatch is PUT /api/v1/webdav's body: the fields to change, a secret
// sent empty clearing it.
type WebDAVPatch struct {
	URL        *string `json:"url,omitempty"`
	Dir        *string `json:"dir,omitempty"`
	User       *string `json:"user,omitempty"`
	Password   *string `json:"password,omitempty"`
	Passphrase *string `json:"passphrase,omitempty"`
	AutoSync   *bool   `json:"autoSync,omitempty"`
}

// WebDAVResult is POST /api/v1/webdav/upload and /restore: how many login
// files and MyTV subscriptions the folder holds after the upload, or this
// device took in.
type WebDAVResult struct {
	Logins             int `json:"logins"`
	TVBoxSubscriptions int `json:"tvboxSubscriptions"`
}

func (c *Core) webdavPath() string { return filepath.Join(c.env.profileDir, "webdav.json") }

func (c *Core) loadWebDAV() webdavConfig {
	var cfg webdavConfig
	if b, err := securestore.ReadFile(c.webdavPath()); err == nil {
		_ = json.Unmarshal(b, &cfg) // a damaged file leaves the fields empty
	}
	return cfg
}

func (c *Core) webdavView(cfg webdavConfig) WebDAVView {
	v := WebDAVView{URL: cfg.URL, Dir: cfg.Dir, User: cfg.User, PasswordSet: cfg.Password != "", PassphraseSet: cfg.Passphrase != "", AutoSync: cfg.AutoSync}
	st := c.sync.syncer.Status()
	if !st.At.IsZero() {
		v.SyncedAt = st.At.UnixMilli()
	}
	v.SyncUp, v.SyncDown, v.SyncError = st.Up, st.Down, st.Error
	return v
}

func (cfg webdavConfig) client() davsync.Client {
	return davsync.Client{Config: davsync.Config{URL: cfg.URL, Dir: cfg.Dir, User: cfg.User, Password: cfg.Password}, HTTP: webdavHTTP}
}

func (c *Core) getWebDAV(*http.Request) (any, error) { return c.webdavView(c.loadWebDAV()), nil }

func (c *Core) putWebDAV(r *http.Request) (any, error) {
	var p WebDAVPatch
	if err := decodeBody(r, &p); err != nil {
		return nil, err
	}
	cfg := c.loadWebDAV()
	for _, f := range []struct{ to, from *string }{{&cfg.URL, p.URL}, {&cfg.Dir, p.Dir}, {&cfg.User, p.User}, {&cfg.Password, p.Password}, {&cfg.Passphrase, p.Passphrase}} {
		if f.from != nil {
			*f.to = *f.from
		}
	}
	if cfg.Passphrase != "" && len([]rune(cfg.Passphrase)) < davsync.MinPassphrase {
		return nil, errBadRequest("账号口令至少 8 个字符")
	}
	if p.AutoSync != nil {
		cfg.AutoSync = *p.AutoSync
	}
	if cfg.AutoSync && (cfg.URL == "" || cfg.Passphrase == "") {
		return nil, errBadRequest("自动同步要先填好 WebDAV 地址和账号口令")
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := writeFileAtomic(c.webdavPath(), b); err != nil {
		return nil, err
	}
	c.sync.auto.SetOn(cfg.AutoSync, time.Second)
	return c.webdavView(cfg), nil
}

func (c *Core) webdavTest(r *http.Request) (any, error) {
	ctx, cancel := context.WithTimeout(r.Context(), webdavTimeout)
	defer cancel()
	return map[string]bool{"ok": true}, c.loadWebDAV().client().Check(ctx)
}

// webdavUpload seals this device's logins into the folder, over those the
// desktop or another device put there, and adds its MyTV subscriptions to
// the folder's.
func (c *Core) webdavUpload(r *http.Request) (any, error) {
	cfg := c.loadWebDAV()
	if cfg.Passphrase == "" {
		return nil, errBadRequest("先填账号口令")
	}
	ctx, cancel := context.WithTimeout(r.Context(), webdavTimeout)
	defer cancel()
	dav := cfg.client()
	files := c.accountFiles()
	local := c.localTVBoxState()
	local.Subscriptions = tvbox.BackupSubscriptions(local.Subscriptions)
	if len(files) == 0 && len(local.Subscriptions) == 0 {
		return nil, errBadRequest("这台设备还没有可同步的登录账号或影视订阅源")
	}
	// Validate both the input and any existing TV backup before writing
	// even the account file. A broken backup must not be overwritten.
	var payload []byte
	var subs int
	if len(local.Subscriptions) > 0 {
		cloud, err := readTVBoxBackup(ctx, dav)
		if err != nil {
			return nil, err
		}
		if cloud != nil {
			local = tvbox.MergeBackup(*cloud, local)
		}
		payload, err = tvbox.BackupState(local)
		if err != nil {
			return nil, err
		}
		subs = len(tvbox.BackupSubscriptions(local.Subscriptions))
	}
	n, err := dav.UploadAccounts(ctx, files, "android", cfg.Passphrase, time.Now())
	if err != nil {
		return nil, err
	}
	if payload != nil {
		dir, err := dav.Collection(ctx, true)
		if err != nil {
			return nil, err
		}
		if err := dav.Put(ctx, dir.JoinPath(tvbox.BackupName), payload); err != nil {
			return nil, err
		}
	}
	return WebDAVResult{Logins: n, TVBoxSubscriptions: subs}, nil
}

// webdavRestore signs this device in as the folder's logins say, platform
// by platform; a platform they lack keeps its own. The folder's MyTV
// subscriptions join this device's, and MyTV reloads on them at once.
func (c *Core) webdavRestore(r *http.Request) (any, error) {
	cfg := c.loadWebDAV()
	if cfg.Passphrase == "" {
		return nil, errBadRequest("先填账号口令")
	}
	ctx, cancel := context.WithTimeout(r.Context(), webdavTimeout)
	defer cancel()
	dav := cfg.client()
	acc, ok, err := dav.DownloadAccounts(ctx, cfg.Passphrase)
	if err != nil {
		return nil, err
	}
	tvState, subs, err := c.cloudTVBoxState(ctx, dav)
	if err != nil {
		return nil, err
	}
	var files []davsync.File
	if ok {
		files = acc.Files
	}
	logins := len(files)
	if tvState != nil {
		files = append(files, davsync.File{Path: tvboxStatePath, Data: tvState})
	}
	if len(files) == 0 {
		return nil, errors.New("云端还没有登录账号或影视订阅源备份，先在电脑或另一台设备上传")
	}
	if _, err := c.importFiles(files); err != nil {
		return nil, err
	}
	return WebDAVResult{Logins: logins, TVBoxSubscriptions: subs}, nil
}

// localTVBoxState is this device's MyTV state as its store keeps it on disk;
// empty when there is none or it does not parse.
func (c *Core) localTVBoxState() tvbox.State {
	var st tvbox.State
	if b, err := securestore.ReadFile(filepath.Join(filepath.Dir(c.env.profileDir), filepath.FromSlash(tvboxStatePath))); err == nil {
		if json.Unmarshal(b, &st) != nil {
			return tvbox.State{}
		}
	}
	return st
}

// readTVBoxBackup distinguishes an absent file from a damaged one.
func readTVBoxBackup(ctx context.Context, dav davsync.Client) (*tvbox.State, error) {
	dir, err := dav.Collection(ctx, false)
	if errors.Is(err, davsync.ErrNoBackup) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	b, ok, err := dav.GetOptional(ctx, dir.JoinPath(tvbox.BackupName), tvbox.BackupMaxBytes)
	if err != nil || !ok {
		return nil, err
	}
	var in *tvbox.State
	if err := json.Unmarshal(b, &in); err != nil {
		return nil, fmt.Errorf("云端的影视订阅源备份无法读取：%w", err)
	}
	if in == nil {
		return nil, errors.New("云端的影视订阅源备份为空")
	}
	return in, nil
}

// cloudTVBoxState is the folder's MyTV state added to this device's, ready
// to import over it, and how many subscriptions the backup holds; nil when
// the folder has none, as a backup from before #1143.
func (c *Core) cloudTVBoxState(ctx context.Context, dav davsync.Client) ([]byte, int, error) {
	in, err := readTVBoxBackup(ctx, dav)
	if err != nil || in == nil {
		return nil, 0, err
	}
	merged, err := json.MarshalIndent(tvbox.MergeBackup(c.localTVBoxState(), *in), "", "  ")
	return merged, len(in.Subscriptions), err
}

// accountFiles are this device's logins, by their paths on the desktop.
func (c *Core) accountFiles() []davsync.File {
	root := filepath.Dir(c.env.profileDir)
	rels := []string{"Douyin/fanqie/fanqie-session.json"}
	if c.env.tiktokStore == nil {
		rels = append(rels, sessionFiles[ModeTikTok])
	}
	if entries, err := os.ReadDir(c.env.profileDir); err == nil {
		for _, e := range entries {
			rels = append(rels, "Douyin/"+e.Name())
		}
	}
	var out []davsync.File
	for _, rel := range rels {
		if !davsync.IsAccountPath(rel) {
			continue
		}
		if b, err := securestore.ReadFile(filepath.Join(root, filepath.FromSlash(rel))); err == nil && len(b) > 0 {
			out = append(out, davsync.File{Path: rel, Data: b})
		}
	}
	return out
}
