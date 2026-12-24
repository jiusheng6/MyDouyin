package app

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"douyin/internal/plugin"
	"github.com/egoist/mygo"
)

// The local reader and the visible site share one isolated WebView. Never
// export its cookies, accept JavaScript from plugins or read a Chrome profile.
type hanimeBrowser struct {
	a    *app
	p    *pluginApp
	view *mygo.WebView // UI thread only
}

func (a *app) bindPluginWebSession(p *pluginApp, session *mygo.Session) bool {
	if p.id != plugin.HanimeID {
		return plugin.UseWebSession(p.inst, pluginWebsite{session})
	}
	if plugin.LoginOrigin(p.manifest) != "hanime1.me" || p.manifest.Network.LoginURL != "https://hanime1.me/" {
		return false
	}
	site := &hanimeBrowser{a: a, p: p}
	if !plugin.UseWebSession(p.inst, site) {
		return false
	}
	p.hanime = site
	return true
}

func (*hanimeBrowser) Cookies(*url.URL) ([]*http.Cookie, error) {
	return nil, errors.New("HAnime1 仅使用内置官网会话")
}

func (b *hanimeBrowser) release() {
	if b != nil && b.view != nil {
		b.view.Destroy()
		b.view = nil
	}
}

// UI thread. The same view can be attached to the verification dialog.
// A site challenge, if present, is left for the user to complete there.
func (b *hanimeBrowser) open() (*mygo.WebView, error) {
	a, p := b.a, b.p
	if !a.pluginAlive(p) || p.hanime != b || p.webSession == nil || p.logoutBusy || a.quitting || a.win == nil || webLogoutPending(p.webSession) {
		return nil, context.Canceled
	}
	if b.view != nil && !b.view.IsDestroyed() {
		return b.view, nil
	}
	if a.activePlugin() != p && !(a.split.on && a.pluginOfMode(a.split.side) == p) {
		return nil, context.Canceled
	}
	view, err := newWebView(a.win, mygo.WebViewOptions{URL: "https://hanime1.me/", Page: mygo.PageOptions{
		Untrusted: true, Session: p.webSession, ZoomFactor: 0.8,
	}})
	if err != nil {
		return nil, errors.New("HAnime1 内置官网页面未能打开")
	}
	view.Page().SetAudioMuted(true)
	b.view = view
	return view, nil
}

//go:embed hanime_page.js
var hanimePageJS string

type hanimeEval func(context.Context, string) (any, error)

func (b *hanimeBrowser) HanimePage(ctx context.Context, u *url.URL) (int, string, error) {
	if !plugin.HanimePageAllowed(u) {
		return 0, "", errors.New("HAnime1 页面地址不受支持")
	}
	if err := ctx.Err(); err != nil {
		return 0, "", err
	}
	var v *mygo.WebView
	var err error
	b.a.call(func() {
		if ctx.Err() == nil {
			v, err = b.open()
		}
	})
	if err != nil {
		return 0, "", err
	}
	if v == nil || v.IsDestroyed() {
		return 0, "", context.Canceled
	}
	return readHanimePage(ctx, u, v.Page().EvalContext)
}

func readHanimePage(ctx context.Context, u *url.URL, eval hanimeEval) (int, string, error) {
	if !plugin.HanimePageAllowed(u) {
		return 0, "", errors.New("HAnime1 页面地址不受支持")
	}
	path, _ := json.Marshal(u.RequestURI())
	js := "const path=" + string(path) + ";\n" + hanimePageJS
	ctx, cancel := context.WithTimeout(ctx, 11*time.Second)
	defer cancel()
	for {
		if err := ctx.Err(); err != nil {
			return 0, "", err
		}
		raw, err := eval(ctx, js)
		if ctx.Err() != nil {
			return 0, "", ctx.Err()
		}
		data, _ := raw.(string)
		if err == nil && data != "" && data != "loading" {
			if data == "verify" {
				return 0, "", errors.New("请点右上角「官网验证」，在本机完成验证后关闭窗口")
			}
			if data == "blocked" {
				return 0, "", errors.New("HAnime1 官网拒绝访问，请在「官网验证」中检查网站提示")
			}
			if data == "large" {
				return 0, "", errors.New("HAnime1 页面过大")
			}
			if data == "failed" {
				return 0, "", errors.New("HAnime1 官网加载失败，请检查网络或打开「官网验证」")
			}
			valid := strings.HasPrefix(data, "<html>")
			if plugin.HanimeCommentURL(u) {
				valid = strings.HasPrefix(data, "{") && json.Valid([]byte(data))
			}
			if len(data) > plugin.HanimePageMaxBytes || !valid {
				return 0, "", errors.New("HAnime1 官网返回的页面无效")
			}
			return http.StatusOK, data, nil
		}
		// Navigation may cancel an evaluation. Only retry the local readiness
		// probe. A completed request (including rejection) always exits above.
		select {
		case <-ctx.Done():
			return 0, "", errors.New("HAnime1 官网加载超时，请打开「官网验证」检查页面")
		case <-time.After(160 * time.Millisecond):
		}
	}
}
