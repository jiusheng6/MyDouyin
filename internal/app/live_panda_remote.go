package app

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"

	livepkg "douyin/internal/live"
	"douyin/internal/live/pandalive"
)

// The service's PandaLiveAccount is always the local account. Keep the
// gateway's account and verification status separate, even on network errors.
type remotePandaAccount struct {
	enabled, verified, failed bool
	name                      string
	cancel                    context.CancelFunc
	generation                uint64
}

func (s *remotePandaAccount) stop() {
	s.generation++
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
}

func (l *liveApp) pandaAccount() string {
	if l.pandaRemote.enabled {
		return l.pandaRemote.name
	}
	if svc := l.service(); svc != nil {
		return svc.PandaLiveAccount()
	}
	return ""
}

func (l *liveApp) pandaChecking() bool {
	if l.pandaRemote.enabled {
		return l.pandaRemote.cancel != nil
	}
	return l.pandaLogin.restoring
}

func (a *app) applyPandaRoute(l *liveApp, changed bool) {
	l.pandaBalance.reset()
	r := &l.pandaRemote
	r.stop()
	l.pandaLogin.cancelRestore()
	r.name, r.verified, r.failed = "", false, false
	r.enabled = !a.liveAnonymous && a.remoteEnabled(remotePanda)
	l.pandaMedia.Store(nil)
	if r.enabled {
		if t := a.nativeTransport(remotePanda); t != nil {
			l.pandaMedia.Store(t.HTTPClient())
		}
	}
	if l.hub != nil {
		if r.enabled {
			l.hub.SetRemotePanda(a.remotePandaTransport())
		} else {
			l.hub.SetRemotePanda(nil)
		}
	}
	if r.enabled {
		a.refreshPandaAccount(l)
	} else if !a.liveAnonymous {
		a.liveInitPandaLogin(l)
	}
	if changed {
		if l.auth.platform == livepkg.PlatformPandaLive && l.auth.open {
			a.liveCloseAuthDialog()
		}
		a.liveRefreshPandaRooms()
	}
}

func (a *app) refreshPandaAccount(l *liveApp) {
	l.pandaBalance.reset()
	r := &l.pandaRemote
	if !r.enabled || r.cancel != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	r.cancel = cancel
	gen := r.generation
	t := a.remotePandaTransport()
	go func() {
		defer cancel()
		name, verified, err := pandalive.RemoteAccount(ctx, t)
		a.post(func() {
			if a.ml == nil || a.ml.pandaSession != l.pandaSession || gen != r.generation || !r.enabled {
				return
			}
			r.cancel = nil
			r.failed = err != nil
			changed := r.name != name || r.verified != verified
			r.name, r.verified = name, verified
			if changed {
				a.liveRefreshPandaRooms()
			}
		})
	}()
}

func (a *app) remotePandaAccountPane(c *ui.Context, l *liveApp) {
	r := &l.pandaRemote
	ui.Column(c.Key("panda-server-account")).Fill().Center().Padding(18).Gap(12).Children(func() {
		livePlatformBadge(c, livepkg.PlatformPandaLive, 48)
		ui.Text(c, tl("PandaLive 服务器账号")).FontSize(15).FontWeight(boldWeight(600)).TextColor(pal.strong)
		rawText(c, a.remote.options.origin()).FontSize(12).TextColor(pal.muted).SingleLine()
		switch {
		case l.pandaChecking():
			ui.Spinner(c).Size(22, 22).TextColor(pal.accent)
		case r.failed:
			ui.Text(c, tl("无法检查服务器账号，请确认已登录服务器")).TextColor(pal.muted).FontSize(13).TextAlign(ui.Center)
		case r.name == "":
			ui.Text(c, tl("请在服务器授权 PandaLive，或在远程服务器设置里同步本机登录")).TextColor(pal.muted).FontSize(13).TextAlign(ui.Center)
		default:
			rawText(c, r.name).FontSize(14).FontWeight(boldWeight(600)).TextColor(pal.strong).SingleLine()
			a.livePandaBalanceRow(c, l)
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				if r.verified {
					pandaAgeBadge(c)
				}
				ui.Text(c, tl(onOff(r.verified, "已通过官网年龄验证", "官网尚未确认年龄验证"))).TextColor(pal.text).FontSize(12)
			})
		}
		ui.Row(c).Gap(6).Children(func() {
			if ui.Button(c.Key("panda-server-refresh"), tl("重新检查")).Disabled(l.pandaChecking()).Clicked() {
				a.refreshPandaAccount(l)
			}
			if ui.Button(c.Key("panda-server-manage"), tl("服务器登录与授权")).Clicked() {
				a.openRemoteAccounts()
			}
		})
		if ui.Button(c.Key("panda-server-settings"), tl("远程服务器")).Clicked() {
			a.liveCloseAuthDialog()
			a.openSettings(settingsNetwork)
		}
	})
}
