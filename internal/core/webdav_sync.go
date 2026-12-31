package core

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"douyin/internal/comic"
	"douyin/internal/davsync"
	"douyin/internal/securestore"
)

// webdavSyncFresh is how old the last sync may be before the folder is looked
// at again with nothing changed here.
const webdavSyncFresh = 10 * time.Minute

// webdavSync keeps this device and the WebDAV folder the same on its own:
// logins, watch history, library and settings, whichever side changed them.
type webdavSync struct {
	c      *Core
	syncer davsync.Syncer
	auto   *davsync.Auto
	played atomic.Int64 // when a player last reported its position, in Unix ms
}

func newWebDAVSync(c *Core) *webdavSync {
	s := &webdavSync{c: c, syncer: davsync.Syncer{StatePath: filepath.Join(c.env.profileDir, "webdav-sync.json")}}
	s.auto = davsync.NewAuto(func() error { _, err := s.run(context.Background(), false); return err })
	return s
}

// start syncs once the app has settled, when it is on.
func (s *webdavSync) start() { s.auto.SetOn(s.c.loadWebDAV().AutoSync, 5*time.Second) }

// served follows a request that went through: a write may have changed what
// syncs, and a QR login ends in a poll.
func (s *webdavSync) served(r *http.Request) {
	switch p := r.URL.Path; {
	case strings.HasPrefix(p, "/api/v1/webdav"):
		return
	case p == "/api/v1/play/progress":
		s.played.Store(time.Now().UnixMilli())
	case r.Method == http.MethodGet && !strings.HasPrefix(p, "/api/v1/auth/"):
		return
	}
	s.auto.Changed()
}

func (s *webdavSync) run(ctx context.Context, force bool) (davsync.Status, error) {
	ctx, cancel := context.WithTimeout(ctx, webdavTimeout)
	defer cancel()
	cfg := s.c.loadWebDAV()
	before := s.syncer.Status()
	st, err := s.syncer.Sync(ctx, cfg.client(), cfg.Passphrase, s.sets(force), force, webdavSyncFresh)
	if st != before {
		s.c.env.events.Emit(EvWebDAVSynced, s.c.webdavView(cfg))
	}
	return st, err
}

func (s *webdavSync) sets(force bool) []davsync.Set {
	logins := davsync.LoginSet(
		func(context.Context) ([]davsync.File, error) { return s.c.accountFiles(), nil },
		func(_ context.Context, files []davsync.File) error {
			// Taking a login in closes every mode, and the stream in play.
			if !force && time.Since(time.UnixMilli(s.played.Load())) < time.Minute {
				return davsync.ErrLater
			}
			return s.putLogins(files)
		},
	)
	return append([]davsync.Set{logins, s.settingsSet()}, davsync.DocSets(s.c.env.profileDir, s.editDoc)...)
}

// putLogins signs the modes in as files say and has the app load them again.
func (s *webdavSync) putLogins(files []davsync.File) error {
	if _, err := s.c.importFiles(files); err != nil {
		return err
	}
	for _, f := range files {
		for _, m := range s.c.allModes() {
			rel := sessionFiles[m]
			if pm, ok := s.c.pluginManifest(m); ok {
				rel = "Douyin/" + pm.SessionFileName()
			}
			if rel == f.Path {
				s.c.env.events.Emit(EvAuthUpdated, map[string]any{"mode": m, "signedIn": true, "account": ""})
			}
		}
	}
	return nil
}

// editDoc edits a data file through the mode that has it open. The mode stays
// shut, or open, until the edit is done.
func (s *webdavSync) editDoc(_ context.Context, rel string, edit func([]byte) []byte) error {
	c := s.c
	if rel == davsync.HubDoc {
		if err := c.env.hub.Rewrite(edit); err != nil {
			return err
		}
		if l := c.lazyModeOf(ModeHongguo); l != nil {
			if h, ok := l.loaded().(*hongguoMode); ok {
				h.takeSyncedHistory()
			}
		}
		return nil
	}
	c.profileMu.RLock()
	defer c.profileMu.RUnlock()
	name := path.Base(rel)
	onDisk := func() error {
		file := filepath.Join(filepath.Dir(c.env.profileDir), filepath.FromSlash(rel))
		b, err := securestore.ReadFile(file)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if b = edit(b); b == nil {
			return nil
		}
		return writeFileAtomic(file, b)
	}
	owner := Mode(strings.TrimSuffix(name, "-history.json"))
	switch {
	case strings.HasPrefix(name, "tvbox-"):
		owner = ModeTVBox
	case strings.HasPrefix(name, "live-"):
		owner = ModeLive
	case strings.HasPrefix(name, "fanqie-"):
		owner = ModeFanqie
	case name == "comic-shelf.json" || name == "comic-progress.json":
		owner = "comic"
	}
	l := c.lazyModeOf(owner)
	if l == nil {
		return onDisk()
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	switch m := l.a.(type) {
	case *tvboxMode:
		return m.store.Rewrite(name, edit)
	case *liveMode:
		return m.hub.Follows().Rewrite(edit)
	case *fanqieMode:
		return m.svc.RewriteShelf(edit)
	case *pluginMode:
		if name == string(owner)+"-history.json" {
			return m.hist().Rewrite(edit)
		}
		if p, ok := m.inst.(*comic.PluginInstance); ok {
			return p.ComicManager().Rewrite(name, edit)
		}
	}
	return onDisk()
}

// sharedSettings mean the same on the desktop and here; the others are each
// platform's own.
var sharedSettings = []string{"danmakuBlock", "tiktokRegion"}

const mobileSettings = "mobile#"

func (s *webdavSync) settingsSet() davsync.Set {
	name := func(key string) (string, bool) {
		if k, ok := strings.CutPrefix(key, "shared#"); ok {
			return k, slices.Contains(sharedSettings, k)
		}
		k, ok := strings.CutPrefix(key, mobileSettings)
		_, known := portableSettings(Settings{})[k]
		return k, ok && known
	}
	return davsync.Set{
		Name: "settings",
		Read: func(context.Context) (map[string]davsync.Local, func([]string) []string, error) {
			rows := map[string]davsync.Local{}
			for k, v := range portableSettings(s.c.env.settings.Get()) {
				if k == "theme" || k == "incognito" || k == "incognitoSources" { // the app's own, and this device's for now
					continue
				}
				b, err := json.Marshal(v)
				if err != nil {
					return nil, nil, err
				}
				key := mobileSettings + k
				if slices.Contains(sharedSettings, k) {
					key = "shared#" + k
				}
				rows[key] = davsync.Local{V: b}
			}
			return rows, nil, nil
		},
		Hash:  davsync.HashJSON,
		Takes: func(key string) bool { _, ok := name(key); return ok },
		Apply: func(_ context.Context, rows map[string]json.RawMessage) error {
			defaults := portableSettings(defaultSettings)
			in := map[string]any{}
			for key, raw := range rows {
				k, _ := name(key)
				v := defaults[k] // the desktop leaves a setting out when it is as it came
				if len(raw) > 0 {
					if err := json.Unmarshal(raw, &v); err != nil {
						return err
					}
				}
				in[k] = v
			}
			fromDesktop(in)
			patch, err := json.Marshal(in)
			if err != nil {
				return err
			}
			_, err = s.c.applySettings(patch)
			return err
		},
	}
}

// webdavSyncNow is POST /api/v1/webdav/sync: a sync now, or with resumed, as
// the app comes back to the front, one soon if it is on and due.
func (c *Core) webdavSyncNow(r *http.Request) (any, error) {
	var in struct {
		Resumed bool `json:"resumed"`
	}
	if err := decodeBody(r, &in); err != nil {
		return nil, err
	}
	if in.Resumed {
		c.sync.auto.Resumed()
	} else if _, err := c.sync.run(r.Context(), true); err != nil {
		return nil, err
	}
	return c.webdavView(c.loadWebDAV()), nil
}
