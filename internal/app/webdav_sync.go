package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"douyin/internal/atomicfile"
	"douyin/internal/comic"
	"douyin/internal/companion"
	"douyin/internal/davsync"
	"douyin/internal/dy"
	"douyin/internal/xm"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	webdavSyncFresh = 10 * time.Minute // as in internal/core
	jianguoyunURL   = "https://dav.jianguoyun.com/dav/"
	jianguoyunHelp  = "https://help.jianguoyun.com/?p=2064"
)

// webdavSync keeps this computer and the WebDAV folder the same on its own,
// as the phone and TV do (core.webdavSync). The first window has it.
type webdavSync struct {
	syncer davsync.Syncer
	auto   *davsync.Auto
	status davsync.Status // for the settings page
}

// startWebDAVSync syncs once the app has settled, when it is on.
func (a *app) startWebDAVSync() {
	if a.settingsFile == "" {
		return
	}
	s := &webdavSync{syncer: davsync.Syncer{StatePath: filepath.Join(filepath.Dir(a.settingsFile), "webdav-sync.json")}}
	s.status = s.syncer.Status()
	s.auto = davsync.NewAuto(func() error { return a.webdavSyncRun(s, false) })
	a.davSync = s
	s.auto.SetOn(a.backup.dav.AutoSync, 10*time.Second)
}

// syncChanged is something that syncs having changed here.
func (a *app) syncChanged() {
	if s := a.hostApp().davSync; s != nil {
		s.auto.Changed()
	}
}

func (a *app) webdavSyncRun(s *webdavSync, force bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), webdavTimeout)
	defer cancel()
	cfg := loadWebDAV(webdavFile(a.settingsFile))
	st, err := s.syncer.Sync(ctx, davClient{cfg: cfg}.dav(), cfg.Passphrase, a.webdavSyncSets(force), force, webdavSyncFresh)
	a.postQuiet(func() {
		if s.status != st {
			s.status = st
			for _, w := range a.allWindows() {
				w.invalidateWindow()
			}
		}
	})
	return err
}

func (a *app) webdavSyncSets(force bool) []davsync.Set {
	var fanqie bool
	a.call(func() { fanqie = a.fq != nil && a.fq.svc != nil })
	logins := davsync.LoginSet(func(ctx context.Context) ([]davsync.File, error) {
		var ids []string
		a.call(func() { ids = a.pluginIDs() })
		return a.syncedLogins(ctx, ids, fanqie)
	}, func(_ context.Context, files []davsync.File) (err error) {
		a.call(func() {
			// Taking a login in closes its mode, and the video in play.
			if !force && slices.ContainsFunc(a.allWindows(), func(w *app) bool { s, ok := w.mediaSession(); return ok && s.playing }) {
				err = davsync.ErrLater
				return
			}
			_, _, _, _, err = a.importPCCompanionFilesWithCleanup(files, pcCompanionSettings{}, nil, false, false)
		})
		return err
	})
	logins.Takes = func(key string) bool {
		// Its session is in the system's keychain, which is not to be asked
		// in the background: until MyFanqie is open, nothing tells what is here.
		return davsync.IsAccountPath(key) && (key != companionFanqieSessionPath || fanqie)
	}
	return append([]davsync.Set{logins, a.webdavSettingsSet()}, davsync.DocSets(filepath.Dir(a.settingsFile), a.editSyncDoc)...)
}

// syncedLogins are this computer's logins as a paired TV would get them,
// MyFanqie's only with fanqie. Douyin accounts that came from other devices
// have no page here to be signed in on; they are kept in dy.LoginsFile and
// go along.
func (a *app) syncedLogins(ctx context.Context, pluginIDs []string, fanqie bool) ([]davsync.File, error) {
	exp, err := companionExportParts(ctx, []string{companion.PartSessions}, pluginIDs, fanqie)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(a.settingsFile), dy.LoginsFile))
	if err != nil {
		return exp.Files, nil
	}
	const rel = "Douyin/" + dy.LoginsFile
	i := slices.IndexFunc(exp.Files, func(f davsync.File) bool { return f.Path == rel })
	if i < 0 {
		return append(exp.Files, davsync.File{Path: rel, Data: raw}), nil
	}
	exp.Files[i].Data, err = json.Marshal(dy.MergeLogins(dy.ParseLogins(raw), dy.ParseLogins(exp.Files[i].Data)))
	return exp.Files, err
}

// editSyncDoc edits a data file on the main thread, through the mode that has
// it open.
func (a *app) editSyncDoc(_ context.Context, rel string, edit func([]byte) []byte) (err error) {
	a.call(func() {
		changed := false
		err = a.editDoc(rel, func(b []byte) []byte {
			b = edit(b)
			changed = b != nil
			return b
		})
		if changed {
			a.showSyncedDoc(rel)
		}
	})
	return err
}

func (a *app) editDoc(rel string, edit func([]byte) []byte) error {
	name := path.Base(rel)
	switch {
	case rel == davsync.HubDoc:
		return a.hub.Rewrite(edit)
	case strings.HasPrefix(name, "tvbox-") && a.tv != nil && a.tv.store != nil:
		return a.tv.store.Rewrite(name, edit)
	case rel == "Douyin/"+liveFollowsFile && a.ml != nil && a.ml.follows != nil:
		return a.ml.follows.Rewrite(edit)
	case name == "fanqie-shelf.json" && a.fq != nil && a.fq.svc != nil:
		return a.fq.svc.RewriteShelf(edit)
	case name == "ximalaya-subs.json" && a.xm != nil:
		if c, ok := a.xm.svc.(*xm.Client); ok {
			return c.RewriteSubs(edit)
		}
	case (name == "comic-shelf.json" || name == "comic-progress.json") && a.pluginReg != nil:
		if p, ok := a.pluginReg.Loaded("comic").(comic.ManagerProvider); ok {
			return p.ComicManager().Rewrite(name, edit)
		}
	case strings.HasSuffix(name, "-history.json"):
		if p := a.plugins[strings.TrimSuffix(name, "-history.json")]; p != nil && p.hist != nil {
			return p.hist.Rewrite(edit)
		}
	}
	file := filepath.Join(filepath.Dir(a.settingsFile), filepath.FromSlash(strings.TrimPrefix(rel, "Douyin/")))
	b, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if b = edit(b); b == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return atomicfile.Write(file, b, 0o600)
}

// showSyncedDoc has the lists on screen read what sync changed.
func (a *app) showSyncedDoc(rel string) {
	switch path.Base(rel) {
	case davsync.HubDoc:
		a.hubRev++
		a.hgTakeSyncedHistory()
	case "fanqie-shelf.json":
		if a.fq != nil {
			a.fq.reloadLocal()
		}
	case "ximalaya-subs.json":
		if a.xm != nil {
			a.xm.subsLoaded = false
		}
	case "dislike-filter.json":
		a.biliReloadFilter()
	}
}

// localSettings are the settings of this computer alone, beside those a backup
// leaves out (keepLocal): its windows, tabs, sound and screen.
var localSettings = []string{
	"mode", "windowBounds", "liveWindowSize", "biliWindowSize", "uiScale", "volume", "muted", "incognito",
	"incognitoSources", "softwareRender", "fullScreenMaximized", "channelUses",
	"browserSavedTabs", "browserSavedGroups", "browserSavedActive", "browserSavedWindows",
}

// sharedSettings mean the same on the phone and TV (core's sharedSettings).
var sharedSettings = []string{"danmakuBlock", "tiktokRegion"}

// syncedSettings is s member by member, as settings.json has it.
func syncedSettings(s settings) (map[string]json.RawMessage, error) {
	s.keepLocal(settings{})
	b, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	maps.DeleteFunc(m, func(k string, _ json.RawMessage) bool { return slices.Contains(localSettings, k) })
	return m, nil
}

func (a *app) webdavSettingsSet() davsync.Set {
	const own = "desktop#"
	return davsync.Set{
		Name: "settings",
		Read: func(context.Context) (map[string]davsync.Local, func([]string) []string, error) {
			var m map[string]json.RawMessage
			var err error
			a.call(func() { m, err = syncedSettings(a.current()) })
			if err != nil {
				return nil, nil, err
			}
			rows := map[string]davsync.Local{}
			for k, v := range m {
				rows[onOff(slices.Contains(sharedSettings, k), "shared#", own)+k] = davsync.Local{V: v}
			}
			// A setting back as it came is left out of the file.
			return rows, func(gone []string) []string { return gone }, nil
		},
		Hash: davsync.HashJSON,
		Takes: func(key string) bool {
			k, shared := strings.CutPrefix(key, "shared#")
			return shared && slices.Contains(sharedSettings, k) || strings.HasPrefix(key, own)
		},
		Apply: func(_ context.Context, rows map[string]json.RawMessage) (err error) {
			a.call(func() { err = a.takeSyncedSettings(rows) })
			return err
		},
	}
}

// takeSyncedSettings puts single settings from another device in place, an
// empty one as it came.
func (a *app) takeSyncedSettings(rows map[string]json.RawMessage) error {
	now := a.current()
	m, err := syncedSettings(now)
	if err != nil {
		return err
	}
	for key, v := range rows {
		_, k, _ := strings.Cut(key, "#")
		if len(v) == 0 {
			delete(m, k)
		} else if !slices.Contains(localSettings, k) {
			m[k] = v
		}
	}
	// The computer's own, which syncedSettings left out.
	b, err := json.Marshal(now)
	if err != nil {
		return err
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(b, &all); err != nil {
		return err
	}
	for _, k := range localSettings {
		if v, ok := all[k]; ok {
			m[k] = v
		}
	}
	if b, err = json.Marshal(m); err != nil {
		return err
	}
	next := defaultSettings
	if err := json.Unmarshal(b, &next); err != nil {
		return fmt.Errorf("云端的设置读不出来：%w", err)
	}
	next.keepLocal(now)
	a.applySettings(next, false, "")
	a.saveSettings()
	return nil
}

// webdavSyncNow is 立即同步.
func (a *app) webdavSyncNow() {
	b := &a.backup
	s := a.hostApp().davSync
	if err := a.saveWebDAV(); err != nil || s == nil {
		b.busy = ""
		if err != nil {
			a.toast = err.Error()
		}
		return
	}
	go func() {
		err := a.hostApp().webdavSyncRun(s, true)
		a.post(func() {
			b.busy = ""
			a.toast = onOff(err == nil, fmt.Sprintf("同步完成：上传 %d / 拉取 %d", s.status.Up, s.status.Down), "")
			if err != nil {
				a.toast = "同步失败：" + err.Error()
			}
		})
	}()
}

// setAutoSync turns 自动同步 on or off.
func (a *app) setAutoSync(on bool) {
	b := &a.backup
	if on && (strings.TrimSpace(b.dav.URL) == "" || len([]rune(b.dav.Passphrase)) < davsync.MinPassphrase) {
		a.toast = "自动同步要先填好 WebDAV 地址和至少 8 个字符的账号口令"
		return
	}
	b.dav.AutoSync = on
	if err := a.saveWebDAV(); err != nil {
		a.toast = err.Error()
		return
	}
	if s := a.hostApp().davSync; s != nil {
		s.auto.SetOn(on, time.Second)
	}
}

// webdavSyncRows are the rows of 坚果云 / WebDAV 自动同步.
func (a *app) webdavSyncRows(c *ui.Context, row func(string, string, func()), button func(key, label, doing string, run func())) {
	b := &a.backup
	status := tl("还没有同步过")
	if s := a.hostApp().davSync; s != nil {
		if st := s.status; st.Error != "" {
			status = tl("同步失败：") + tl(st.Error)
		} else if !st.At.IsZero() {
			status = fmt.Sprintf(tl("上次同步 %s · 上传 %d / 拉取 %d"), st.At.Local().Format("01-02 15:04"), st.Up, st.Down)
		}
	}
	row("坚果云 / WebDAV 自动同步", "启动、切回窗口和内容变动后自动比对，只传有变化的部分：登录账号（含抖音）、观看记录、收藏、书架和设置，全部用账号口令加密。电脑、手机和电视填同一个地址和口令", func() {
		on := b.dav.AutoSync
		if ui.Switch(c.Key("davAutoSync"), &on).Label(tl("自动同步开关")).Changed() {
			a.setAutoSync(on)
		}
	})
	row("同步状态", status, func() {
		button("davSync", "立即同步", "同步中…", a.webdavSyncNow)
	})
}

// webdavPresetRow fills in 坚果云's address and points to its app passwords.
func (a *app) webdavPresetRow(c *ui.Context, row func(string, string, func())) {
	row("坚果云", "用户名是坚果云账号邮箱；密码不是登录密码，要在坚果云网页「账户信息 → 安全选项 → 第三方应用管理」里生成应用密码", func() {
		ui.Row(c).Gap(8).Children(func() {
			if ui.Button(c.Key("davPreset"), tl("填入坚果云地址")).Clicked() {
				a.backup.dav.URL = jianguoyunURL
			}
			if ui.Button(c.Key("davPresetHelp"), tl("怎么生成应用密码")).Clicked() {
				go mygo.Shell.OpenExternal(jianguoyunHelp)
			}
		})
	})
}
