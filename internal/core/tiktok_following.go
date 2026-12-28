package core

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"douyin/internal/dy"
	"douyin/internal/tiktok"
)

const ttFollowingPage = "https://www.tiktok.com/following"

//go:embed tiktok_following.js
var ttFollowingPreview string

var ttPageHandle = regexp.MustCompile(`^[A-Za-z0-9_.]{1,32}$`)

type ttPageAccount struct {
	Handle string `json:"handle"`
	Name   string `json:"name"`
	Avatar string `json:"avatar"`
}

// followingFromPage runs only after an empty, successful HTTP response for
// page one. The caller holds authMu. Never reinterpret a verification, login
// error, rate limit, or a valid empty user list as permission to try again.
func (m *ttMode) followingFromPage(ctx context.Context, original error) ([]dy.User, string, error) {
	var reply *tiktok.BrowserReplyError
	if !errors.As(original, &reply) || reply.Status != http.StatusOK || !errors.Is(reply, tiktok.ErrEmptyResponse) ||
		m.e.tiktokStore == nil || !m.e.bridge.localBrowser("tiktok") || ctx.Err() != nil {
		return nil, "", original
	}
	// Report only a fixed observation in the expandable request details. Do
	// not echo a page, URL, raw browser error or any part of the account.
	unavailable := func(reason string) ([]dy.User, string, error) {
		e := ttBrowserError(reply)
		e.Message += " " + reason
		return nil, "", e
	}
	m.mu.Lock()
	account := m.account
	m.mu.Unlock()
	if account.Handle == "" && account.AuthorID == "" {
		return unavailable("尚未核实当前账号，未读取官网名单。请在账号页点「重新检查」。")
	}
	seeds := m.e.seedCookies("tiktok", ttFollowingPage)
	if !tiktok.LoggedIn(seeds) {
		return nil, "", tiktok.ErrNeedLogin
	}
	call, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	result, err := bridgeEval(call, m.e.bridge, ttFollowingPage, ttFollowingPreview, false, seeds...)
	if err != nil {
		if errors.Is(err, tiktok.ErrVerificationBusy) || errors.Is(err, tiktok.ErrNeedLogin) {
			return nil, "", err
		}
		return unavailable("服务器浏览器未能打开官网关注页。")
	}
	// Require that the browser is still using the saved account after navigation.
	before, err := m.e.tiktokStore.BrowserScope(seeds)
	if err != nil || before == "" {
		return unavailable("未能确认服务器会话。")
	}
	after, err := m.e.tiktokStore.BrowserScope(result.Cookies)
	if err != nil || after != before {
		return unavailable("官网会话发生变化，未使用页面中的名单。")
	}
	var page struct {
		State    string          `json:"state"`
		Handle   string          `json:"handle"`
		SecUID   string          `json:"secUid"`
		Accounts []ttPageAccount `json:"accounts"`
	}
	if len(result.Value) > 128<<10 || json.Unmarshal(result.Value, &page) != nil {
		return unavailable("未识别官网关注页的内容。")
	}
	switch page.State {
	case "verification":
		return nil, "", tiktok.ErrVerify
	case "login":
		return nil, "", &Error{Status: 409, Code: "tiktok_browser_login", Action: ActionNone, Message: "TikTok 关注页显示需要登录，现有授权已保留。请在账号页重新检查。"}
	case "ready":
	default:
		return unavailable("官网关注页未显示可核对的账号信息。")
	}
	if account.AuthorID != "" && page.SecUID != "" {
		if page.SecUID != account.AuthorID {
			return unavailable("官网账号与授权账号不一致，未使用页面中的名单。")
		}
	} else if account.Handle == "" || !strings.EqualFold(page.Handle, account.Handle) {
		return unavailable("未能确认官网和服务器使用同一账号。")
	}
	users := make([]dy.User, 0, min(50, len(page.Accounts)))
	seen := make(map[string]bool)
	for _, p := range page.Accounts {
		handle := strings.ToLower(p.Handle)
		if !ttPageHandle.MatchString(p.Handle) || strings.HasSuffix(handle, ".") || seen[handle] || strings.EqualFold(handle, account.Handle) {
			continue
		}
		seen[handle] = true
		name := strings.TrimSpace(p.Name)
		if name == "" || len(name) > 256 {
			name = p.Handle
		}
		users = append(users, dy.User{ID: "@" + p.Handle, Handle: p.Handle, Name: name, Avatar: tiktok.SafePreviewURL(p.Avatar), FollowStatus: 1})
		if len(users) == 50 {
			break
		}
	}
	if len(users) == 0 {
		return unavailable("已核对官网账号，但页面没有显示可读取的已关注名单。")
	}
	return users, "完整关注列表暂时不可用，以下是 TikTok 官网关注页当前显示的部分账号。", nil
}

// A rendered profile link identifies a handle, not the secUid required by
// Posts. Resolve only the account the viewer clicked, never the whole list.
func (m *ttMode) pageCreatorFeed(ctx context.Context, key, cursor string) (FeedPage, error) {
	if cursor != "" && !strings.HasPrefix(cursor, "author:"+key+"#") {
		return FeedPage{}, errBadRequest("作者分页不匹配，请刷新")
	}
	handle := strings.TrimPrefix(key, "@")
	if !ttPageHandle.MatchString(handle) || strings.HasSuffix(handle, ".") {
		return FeedPage{}, errBadRequest("TikTok 账号格式不正确")
	}
	if err := ctx.Err(); err != nil {
		return FeedPage{}, err
	}
	var out FeedPage
	var secUID string
	if cursor == "" {
		p, err := m.api().Profile(handle)
		if err != nil {
			return out, m.err(err)
		}
		secUID = ttAccountAuthorID(p)
		if !ttSelfSecUID.MatchString(secUID) || !strings.EqualFold(p.Handle, handle) || strings.EqualFold(secUID, handle) {
			return out, ErrUpstream(errors.New("暂时无法核实该 TikTok 作者，请刷新关注列表"))
		}
		extra := creatorExtra(p.FollowStatus > 0, m.c.HasSession() && p.UID != "", p.Signature, p.Followers, int64(p.Liked), int64(p.Works))
		extra["uid"], extra["handle"] = p.UID, p.Handle
		out.Hero = authorHero(m.e, ModeTikTok, secUID, firstNonEmptyString(p.Name, p.Handle), p.Avatar, dyUserSummary(p), extra)
	}
	// cursorPages retains the pager (and its resolved ID) after the first page.
	vs, next, err := m.pages.page(ctx, "author:"+key, cursor, func() dy.Pager[dy.Video] { return m.api().Posts(secUID) })
	if err != nil {
		return FeedPage{}, m.err(err)
	}
	out.Items = shortCards(m.e, ModeTikTok, m.videos, vs, false, false)
	out.NextCursor, out.HasMore = next, next != ""
	return out, nil
}
