package app

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"douyin/internal/core"
	"douyin/internal/plugin"
	"douyin/internal/remotejp"
	"github.com/egoist/mygo/ui"
)

// HAnime has its own HTTPS origin and browser session. An absent or invalid
// address must never fall back to the general (often Japanese) server.
func (o remoteOptions) hanimeServer() string {
	origin := remoteOrigin(o.HanimeOrigin)
	if origin == remoteOrigin(remoteJapan) {
		return ""
	}
	return origin
}

func (a *app) hanimeRouteSettings(s *settingsUI) {
	r, c := &a.remote, s.c
	s.block("HAnime1", "影视剧集 · 独立服务器 · 本地 · 远程", func() {
		ui.Row(c).AlignItems(ui.Center).Gap(9).Wrap().Children(func() {
			if logo := a.pluginLogo(plugin.HanimeID); logo != nil {
				ui.Image(c, logo).Size(20, 20).Fit(ui.Contain)
			}
			networkLabel(c, "HAnime1")
			ui.Box(c).Grow(1)
			s.seg("remote-hanime", "HAnime1", onOff(r.options.HanimeRemote, "远程", "本地"), []string{"本地", "远程"}, func(choice string) {
				if choice == "远程" && (r.options.hanimeServer() == "" || remoteOrigin(r.hanimeDraft) != r.options.HanimeOrigin) {
					r.hanimeStatus = "请先应用可用的独立服务器地址"
					return
				}
				old := r.options
				r.options.HanimeRemote = choice == "远程"
				r.hanimeStatus = ""
				if old != r.options {
					a.refreshRemotePlatforms(old, false)
					a.saveSettings()
				}
			})
		})
		ui.Row(c).Wrap().AlignItems(ui.Center).Gap(8).Children(func() {
			before := r.hanimeDraft
			in := networkField(c.Key("hanime-origin"), &r.hanimeDraft, "HAnime1 独立服务器地址", "https://media.example.com").Basis(254)
			if before != r.hanimeDraft {
				r.hanimeStatus = ""
			}
			apply := in.Submitted()
			if ui.Button(c.Key("hanime-apply"), tl("应用")).Height(34).Clicked() {
				apply = true
			}
			ready := r.options.hanimeServer() != "" && remoteOrigin(r.hanimeDraft) == r.options.HanimeOrigin
			if ui.Button(c.Key("hanime-login"), tl("登录独立站")).Height(34).Disabled(!ready || r.busy || r.win != nil).Clicked() {
				origin := r.options.HanimeOrigin
				a.post(func() {
					if !a.quitting && r.win == nil && r.options.hanimeServer() == origin {
						a.showRemoteAccounts(origin, remoteHanime)
					}
				})
			}
			if apply {
				cfg := r.options
				cfg.HanimeOrigin = remoteOrigin(r.hanimeDraft)
				if strings.TrimSpace(r.hanimeDraft) == "" {
					cfg.HanimeRemote = false
				} else if cfg.hanimeServer() == "" {
					r.hanimeStatus = "请填独立的 HTTPS 海雀站点，不能使用预设日本站"
					return
				}
				old := r.options
				if cfg.HanimeOrigin != old.HanimeOrigin {
					cfg.HanimeRemote = false
				}
				r.configure(cfg)
				if old != cfg {
					a.refreshRemotePlatforms(old, false)
					a.saveSettings()
				}
				r.hanimeStatus = onOff(cfg.HanimeOrigin == "", "已清除独立地址，使用本地", "已保存独立地址，登录后可选择远程")
			}
		})
		networkHint(c, firstNonEmptyStr(r.hanimeStatus, "本地沿用本机海外网络。远程需单独登录海雀站点，日本出口不可用。"))
	})
}

func (a *app) reloadHanime() {
	if p := a.plugins[plugin.HanimeID]; p != nil {
		a.pluginSuspend(p.id)
		delete(a.plugins, p.id)
		if m := pluginMode(p.id); a.mode == m || a.split.on && a.split.side == m {
			a.pluginEnsureLoadedFor(a.ensurePlugin(p.id))
		}
	}
}

// An authenticated native adapter. Keep the script's local history but do
// not load its website cookies or ask the desktop to visit a remote CDN.
type hanimeServerPlugin struct {
	plugin.BaseInstance
	api      nativeVideoAPI
	mu       sync.Mutex
	selected *serverVideoClient
}

func (h *hanimeServerPlugin) service(ctx context.Context) (*serverVideoClient, error) {
	if h.api == nil {
		return nil, errors.New("请在网络与互联中设置 HAnime1 独立服务器")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.selected != nil {
		return h.selected, nil
	}
	var list struct{ Plugins []core.PluginInfo }
	if err := h.api.JSON(ctx, "GET", "/api/v1/plugins", nil, &list); err != nil {
		if errors.Is(err, remotejp.ErrLogin) {
			return nil, errors.New("请在网络与互联的 HAnime1 栏登录独立站")
		}
		return nil, err
	}
	for _, id := range []string{plugin.HanimeRemoteID, plugin.HanimeID} {
		if slices.ContainsFunc(list.Plugins, func(p core.PluginInfo) bool { return p.ID == id }) {
			h.selected = &serverVideoClient{api: h.api, mode: core.Mode(id)}
			return h.selected, nil
		}
	}
	return nil, errors.New("独立站未启用 HAnime1 插件，请检查站点配置")
}
func (h *hanimeServerPlugin) MediaClient() *http.Client {
	if h.api == nil {
		return nil
	}
	return h.api.HTTPClient()
}
func hanimeServerImage(path string) string {
	if !strings.HasPrefix(path, "/api/v1/image?") {
		return ""
	}
	return path
}
func hanimeCard(c core.MediaCard) plugin.CatalogCard {
	return plugin.CatalogCard{ID: c.ID, WorkID: c.ID, Title: c.Title, PosterURL: hanimeServerImage(c.Cover), Remarks: c.Badge, ContentKind: "movie", Playable: true}
}
func hanimeCards(cards []core.MediaCard) []plugin.CatalogCard {
	out := make([]plugin.CatalogCard, 0, len(cards))
	for _, c := range cards {
		out = append(out, hanimeCard(c))
	}
	return out
}
func (h *hanimeServerPlugin) HomeFeed(ctx context.Context, cursor string) (plugin.HomeFeed, error) {
	s, e := h.service(ctx)
	if e != nil {
		return plugin.HomeFeed{}, e
	}
	p, e := s.feed(ctx, "home", cursor)
	if e != nil {
		return plugin.HomeFeed{}, e
	}
	out := plugin.HomeFeed{HasMore: p.HasMore, NextCursor: p.NextCursor}
	for _, sec := range p.Shelves {
		out.Sections = append(out.Sections, plugin.FeedSection{ID: sec.ID, Title: sec.Title, Cards: hanimeCards(sec.Items)})
	}
	return out, nil
}
func (h *hanimeServerPlugin) BrowseCatalog(ctx context.Context, q plugin.BrowseQuery) (plugin.BrowsePage, error) {
	s, e := h.service(ctx)
	if e != nil {
		return plugin.BrowsePage{}, e
	}
	var p core.FeedPage
	cursor := ""
	if q.Page > 1 {
		cursor = strconv.Itoa(q.Page)
	}
	if q.Query != "" {
		p, e = s.search(ctx, q.Query, cursor)
	} else {
		filters := url.Values{}
		if q.Genre != "" {
			filters.Set("genre", q.Genre)
		}
		if q.Sort != "" {
			filters.Set("sort", q.Sort)
		}
		p, e = s.filteredFeed(ctx, "catalog", cursor, filters)
	}
	return plugin.BrowsePage{Cards: hanimeCards(p.Items), HasMore: p.HasMore, Page: max(q.Page, 1)}, e
}
func (h *hanimeServerPlugin) Detail(ctx context.Context, id string) (plugin.WorkDetail, error) {
	s, e := h.service(ctx)
	if e != nil {
		return plugin.WorkDetail{}, e
	}
	d, e := s.detail(ctx, id)
	return plugin.WorkDetail{Card: hanimeCard(d.Card), Description: d.Description, TotalEpisodeCount: 1, CurrentEpisodeCount: 1}, e
}
func (h *hanimeServerPlugin) Episodes(ctx context.Context, id string, offset, limit int) (plugin.EpisodePage, error) {
	out := plugin.EpisodePage{Offset: offset, Limit: limit, TotalCount: 1}
	if offset == 0 {
		out.Episodes = []plugin.EpisodeItem{{ID: id, Token: id, Title: tl("正片"), Number: 1}}
	}
	return out, ctx.Err()
}
func (h *hanimeServerPlugin) AllEpisodes(ctx context.Context, id string) ([]plugin.EpisodeItem, error) {
	p, e := h.Episodes(ctx, id, 0, 1)
	return p.Episodes, e
}
func (h *hanimeServerPlugin) Comments(ctx context.Context, id, cursor, root, replyCursor string) (plugin.CommentsPage, error) {
	s, err := h.service(ctx)
	if err != nil {
		return plugin.CommentsPage{}, err
	}
	if root != "" {
		cursor = replyCursor
	}
	page, err := s.comments(ctx, id, root, cursor)
	if err != nil {
		return plugin.CommentsPage{}, err
	}
	out := plugin.CommentsPage{RootID: root}
	if root == "" {
		out.Cursor, out.HasMore = page.NextCursor, page.HasMore
	} else {
		out.ReplyCursor, out.ReplyHasMore = page.NextCursor, page.HasMore
	}
	for _, c := range page.Items {
		item := plugin.CommentItem{
			ID: c.ID, Author: c.Author, Avatar: hanimeServerImage(c.Avatar),
			Text: c.Text, TimeText: c.TimeText, Location: c.Location,
			LikeCount: c.LikeCount, ReplyCount: c.ReplyCount,
			IsAuthor: c.IsAuthor, Pinned: c.Pinned,
		}
		for _, raw := range c.Images {
			if image := hanimeServerImage(raw); image != "" {
				item.Images = append(item.Images, image)
			}
		}
		if root == "" {
			out.Comments = append(out.Comments, item)
		} else {
			out.Replies = append(out.Replies, plugin.CommentReplyItem{CommentItem: item, ReplyTo: c.ReplyTo})
		}
	}
	return out, nil
}

func (h *hanimeServerPlugin) poster(raw string) ([]byte, error) {
	if hanimeServerImage(raw) == "" {
		return nil, errVideoServerURL
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	s, e := h.service(ctx)
	if e != nil {
		return nil, e
	}
	return s.image(ctx, raw)
}
func pluginStreamForPlayer(ctx context.Context, inst plugin.Instance, tok, pref string) (plugin.ResolvedStream, *serverVideoSession, error) {
	h, remote := inst.(*hanimeServerPlugin)
	if !remote {
		st, e := inst.ResolvePlayable(ctx, tok, pref)
		return st, nil, e
	}
	s, e := h.service(ctx)
	if e != nil {
		return plugin.ResolvedStream{}, nil, e
	}
	session, e := s.play(ctx, tok, pref, "")
	if e != nil {
		return plugin.ResolvedStream{}, nil, e
	}
	st := plugin.ResolvedStream{StreamURL: session.StreamURL, URLKind: "mp4", EpisodeID: tok, EpisodeToken: tok, ProviderID: pref}
	if session.StreamType == "hls" {
		st.URLKind = "m3u8"
	}
	for _, q := range session.Qualities {
		if q.Active {
			st.ProviderID, st.Label = q.ID, q.Label
		}
		st.Lines = append(st.Lines, plugin.LineOption{ID: q.ID, ProviderID: q.ID, Label: q.Label, Quality: q.Label, ResolveRequired: true})
	}
	return st, session, nil
}
