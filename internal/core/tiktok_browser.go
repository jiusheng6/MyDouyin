package core

import (
	"context"
	"strings"

	"douyin/internal/dy"
	"douyin/internal/tiktok"
)

// Optional, in-process capability. No Android bridge or generic core route
// can serve a verification image or provide arbitrary browser input.
type ttVerificationBrowser interface {
	VerifyTikTok(context.Context, string, tiktok.VerifyRequest, []dy.Cookie) (tiktok.VerifyView, []dy.Cookie, error)
	ForgetTikTok()
}

func (m *ttMode) forgetBrowser() {
	if m.e.tiktokStore != nil && m.e.bridge != nil {
		if v, ok := m.e.bridge.browser.(ttVerificationBrowser); ok {
			v.ForgetTikTok()
		}
	}
}

// TikTokBrowser holds the same profile and account locks as login changes
// for one request. No lock is held while a person is reading the dialog.
func (c *Core) TikTokBrowser(ctx context.Context, owner string, cmd tiktok.VerifyRequest) (tiktok.VerifyView, error) {
	var empty tiktok.VerifyView
	if owner == "" || !cmd.Valid() {
		return empty, tiktok.ErrVerificationInput
	}
	if c.env.tiktokStore == nil || !c.env.bridge.localBrowser("tiktok") {
		return empty, tiktok.ErrVerificationUnavailable
	}
	b, ok := c.env.bridge.browser.(ttVerificationBrowser)
	if !ok {
		return empty, tiktok.ErrVerificationUnavailable
	}
	c.profileMu.RLock()
	defer c.profileMu.RUnlock()
	a, err := c.modeLocked(ModeTikTok)
	if err != nil {
		return empty, err
	}
	m, ok := a.(*ttMode)
	if !ok {
		return empty, tiktok.ErrVerificationUnavailable
	}
	m.authMu.Lock()
	defer m.authMu.Unlock()
	if ctx.Err() != nil {
		return empty, ctx.Err()
	}
	seeds := c.env.seedCookies("tiktok", webHome["tiktok"])
	if !m.c.HasSession() || !tiktok.LoggedIn(seeds) {
		return empty, tiktok.ErrNeedLogin
	}
	if cmd.Action == "open_comments" {
		v, ok := m.videos.get(cmd.VideoID)
		if !ok || v.ID != cmd.VideoID || v.Live != nil || !ttPageHandle.MatchString(v.AuthorHandle) || strings.HasSuffix(v.AuthorHandle, ".") {
			return empty, tiktok.ErrVerificationVideo
		}
		cmd.Author = v.AuthorHandle
	}
	view, cs, err := b.VerifyTikTok(ctx, owner, cmd, seeds)
	if err != nil {
		return empty, err
	}
	if cmd.Action == "finish" {
		before, err := c.env.tiktokStore.BrowserScope(seeds)
		if err != nil || before == "" {
			return empty, tiktok.ErrNeedLogin
		}
		after, err := c.env.tiktokStore.BrowserScope(cs)
		if err != nil || after != before {
			return empty, tiktok.ErrNeedLogin
		}
		if m.c.SaveCookies(cs) != nil {
			return empty, tiktok.ErrCookieStore
		}
	}
	return view, nil
}
