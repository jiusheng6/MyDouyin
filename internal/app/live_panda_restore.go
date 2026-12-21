package app

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo/ui"

	livepkg "douyin/internal/live"
	"douyin/internal/live/pandalive"
)

// Keep the login beside this profile's settings, outside the image cache,
// exported subscriptions, WebDAV settings and companion cookie bundle.
type pandaLoginState struct {
	path       string
	remember   bool
	saved      bool
	restoring  bool
	retry      bool
	cancel     context.CancelFunc
	generation uint64
}

func (s *pandaLoginState) cancelRestore() {
	s.generation++
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.restoring, s.retry = false, false
}

func (a *app) liveInitPandaLogin(l *liveApp) {
	if !pandaLoginStorageAvailable() || a.liveDir() == "" {
		return
	}
	l.pandaLogin.path = filepath.Join(a.liveDir(), "pandalive-login.dpapi")
	l.pandaLogin.remember = true
	a.liveRestorePandaLogin(l)
}

func (a *app) liveRestorePandaLogin(l *liveApp) {
	s := &l.pandaLogin
	svc := l.service()
	if s.path == "" || svc == nil || s.restoring || svc.PandaLiveAccount() != "" {
		return
	}
	// Read once per MyLive instance. A failed online check must not silently
	// sign the user in or erase credentials during a temporary outage.
	s.cancelRestore()
	cookies, err := loadPandaLogin(s.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return
	case err != nil:
		s.retry = true
		a.toast = "无法读取 PandaLive 登录，请在账号页重试"
		return
	case len(cookies) == 0:
		a.toast = "PandaLive 登录已过期，请重新登录"
		a.liveForgetPandaLogin(l)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	s.restoring, s.cancel = true, cancel
	gen := s.generation
	go func() {
		defer cancel()
		account, err := svc.SignInPandaLive(ctx, cookies)
		a.post(func() {
			if a.ml == nil || a.ml.pandaSession != l.pandaSession || s.generation != gen {
				return
			}
			s.restoring, s.cancel = false, nil
			switch {
			case pandalive.IsLoginExpired(err):
				a.toast = "PandaLive 登录已过期，请重新登录"
				a.liveForgetPandaLogin(l)
			case err != nil || account == "":
				s.retry = true
				a.toast = "暂时无法恢复 PandaLive 登录，可在账号页重试"
			case svc.PandaLiveAccount() == account:
				s.saved = true
				a.liveRefreshPandaRooms()
			}
		})
	}()
}

// The UI thread commits only a confirmed sign-in, after checking the dialog
// generation. Neither a cancelled login nor a late restore may recreate it.
func (a *app) liveRememberPandaLogin(l *liveApp, cookies []*http.Cookie) {
	s := &l.pandaLogin
	if s.path == "" {
		return
	}
	if !s.remember {
		a.liveForgetPandaLogin(l)
		return
	}
	if err := savePandaLogin(s.path, cookies); err != nil {
		a.toast = "已登录，但未能加密保存，下次需要重新登录"
		a.liveForgetPandaLogin(l)
		return
	}
	s.saved = true
}

func (a *app) liveForgetPandaLogin(l *liveApp) {
	s := &l.pandaLogin
	s.cancelRestore()
	s.saved = false
	if s.path != "" && removePandaLogin(s.path) != nil {
		a.toast = "无法清除本机保存的 PandaLive 登录，请检查目录权限"
	}
}

func (a *app) livePandaRestorePane(c *ui.Context, l *liveApp) {
	ui.Column(c).Fill().Center().Gap(12).Padding(20).Children(func() {
		livePlatformBadge(c, livepkg.PlatformPandaLive, 48)
		if l.pandaLogin.restoring {
			ui.Spinner(c).Size(24, 24).TextColor(pal.accent)
			ui.Text(c, tl("正在恢复 PandaLive 登录…")).TextColor(pal.muted).FontSize(13)
			return
		}
		ui.Text(c, tl("暂时无法恢复登录，已保留本机记录")).FontSize(13).TextColor(pal.text).TextAlign(ui.Center)
		ui.Row(c).Gap(8).Children(func() {
			if ui.Button(c.Key("panda-restore-retry"), tl("重试")).Clicked() {
				a.liveRestorePandaLogin(l)
			}
			if ui.Button(c.Key("panda-restore-new"), tl("打开 PandaLive 官网")).Clicked() {
				a.liveStartPandaLogin()
			}
			if ui.Button(c.Key("panda-restore-clear"), tl("清除登录记录")).Clicked() {
				a.liveForgetPandaLogin(l)
			}
		})
	})
}
