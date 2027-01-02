package core

import (
	"bytes"
	"cmp"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"douyin/internal/bili"
	"douyin/internal/dy"
	"douyin/internal/hub"
	"douyin/internal/live"
	"douyin/internal/live/livehub"
	"douyin/internal/live/pandalive"
	"douyin/internal/media"
	"douyin/internal/netproxy"
	"douyin/internal/securestore"
)

func init() { constructors[ModeLive] = newLiveMode }

// newLiveHTTPClient builds ModeLive's HTTP client: through resolver's
// overseas proxy for the overseas platforms (live.Overseas), and with a nil
// resolver, which takes only the system proxy, for the domestic ones and link
// resolution. Tests swap in a mock transport.
var newLiveHTTPClient = func(resolver *netproxy.Resolver) *http.Client {
	tr := netproxy.NewTransport(resolver.Proxy)
	tr.TLSClientConfig = &tls.Config{CipherSuites: live.LegacyCipherSuites()}
	return &http.Client{
		Timeout:   12 * time.Second,
		Transport: tr,
	}
}

// newLiveStreamClient returns an optional timeout-free HTTP client for
// PlayScope.Stream; nil uses internal/media's default streaming transport.
var newLiveStreamClient = func(m *liveMode, p live.Platform) *http.Client {
	if p == live.PlatformBili && m.bili != nil {
		return m.bili.MediaClient()
	}
	if live.Overseas(p) {
		return m.overseasMedia
	}
	return nil
}

const (
	liveChLive           = "live"
	liveChAll            = "all"
	liveChHuya           = "huya"
	liveChDouyu          = "douyu"
	liveChBili           = "bilibili"
	liveChDouyin         = "douyin"
	liveChPandaLive      = "pandalive"
	liveChTwitch         = "twitch"
	liveChKick           = "kick"
	liveChSOOP           = "soop"
	liveChRecBili        = "rec_bili"
	liveChRecDY          = "rec_dy"
	liveChRecPandaLive   = "rec_pandalive"
	liveChPandaAdult     = "adult_pandalive"
	liveChPandaFollowing = "following_pandalive"
	liveChRecHuya        = "rec_huya"
	liveChRecDyu         = "rec_douyu"
	liveChRecTw          = "rec_twitch"
	liveChRecKick        = "rec_kick"
	liveChRecSOOP        = "rec_soop"
	liveGroupPref        = "group:"

	liveH264RouteID     = "h264-fallback"
	liveH264RoutePrefix = "h264:"
	douyinSignPageURL   = "https://live.douyin.com/robots.txt"
)

type liveMode struct {
	base
	e              *env
	proxy          netproxy.Resolver
	domesticClient *http.Client
	apiClient      *http.Client
	overseasMedia  *http.Client
	hub            *livehub.Hub
	pandaLogin     pandaWebLogin
	pandaChats     pandaChatRegistry
	bili           bili.Service
	dy             *dy.Client
	dyPages        *cursorPages[dy.Video]
	overseasProxy  atomic.Bool
	hotPages       *cursorPages[live.SearchRoom]
	areas          *adaptCache[[]live.Area]
	hotCtx         context.Context // the hot lists', which outlive the request that starts one
	stopHot        context.CancelFunc

	qrMu                          sync.Mutex
	qr                            *liveQR
	huyaLoginBase, douyuLoginBase string // "" is the platforms' own; tests point them elsewhere
}

func newLiveMode(e *env) (adapter, error) {
	m := &liveMode{
		e:        e,
		dyPages:  newCursorPages[dy.Video](),
		hotPages: newCursorPages[live.SearchRoom](),
		areas:    newAdaptCache[[]live.Area](8),
	}
	m.hotCtx, m.stopHot = context.WithCancel(context.Background())
	if e.settings != nil {
		_ = m.SetProxy(e.settings.Get().ProxyURL)
	}

	var biliSvc bili.Service
	if a, err := e.peerMode(ModeBili); err == nil {
		if bm, ok := a.(*biliMode); ok {
			biliSvc = bm.service()
		}
	}
	if biliSvc == nil {
		biliSvc = newBiliService(bili.Config{ProfileDir: e.profileDir, Direct: true})
	}

	var dyCli *dy.Client
	if a, err := e.peerMode(ModeDouyin); err == nil {
		if dm, ok := a.(*dyMode); ok {
			dyCli = dm.c
		}
	}
	if dyCli == nil {
		if c, err := dy.New(); err == nil {
			c.SetWeb(e.Web("douyin"))
			dyCli = c
		}
	}

	m.bili = biliSvc
	m.dy = dyCli

	followsPath := ""
	if e.profileDir != "" {
		followsPath = filepath.Join(e.profileDir, "live-follows.json")
	}
	m.domesticClient = newLiveHTTPClient(nil)
	m.apiClient = newLiveHTTPClient(&m.proxy)
	m.overseasMedia = &http.Client{Transport: m.apiClient.Transport}
	douyuCookiePath := ""
	if e.profileDir != "" {
		douyuCookiePath = filepath.Join(e.profileDir, "douyu-cookies.json")
	}
	lh, err := livehub.New(livehub.Config{
		HTTPClient:            m.domesticClient,
		OverseasHTTPClient:    m.apiClient,
		FollowsPath:           followsPath,
		HuyaCookies:           func() string { return liveCredential(e.profileDir, live.PlatformHuya) },
		DouyuCookies:          func() string { return liveCredential(e.profileDir, live.PlatformDouyu) },
		TwitchToken:           func() string { return liveCredential(e.profileDir, live.PlatformTwitch) },
		SOOPCookies:           func() string { return liveCredential(e.profileDir, live.PlatformSOOP) },
		DouyuCookiesUpdated:   func(cs []*http.Cookie) { mergeLiveCookieFile(douyuCookiePath, cs, ".douyu.com") },
		DouyuCookiesUpdatedAt: func() time.Time { return liveCookieFileModTime(douyuCookiePath) },
		Bili:                  biliSvc,
		Douyin:                dyCli,
		DouyinWSSign:          m.signDouyinWS,
	})
	if err != nil {
		return nil, err
	}
	m.hub = lh
	m.pandaLogin = newPandaWebLogin(e.profileDir)
	return m, nil
}

func (m *liveMode) Info(context.Context) ModeInfo {
	st := m.Auth(context.Background())
	return ModeInfo{Ready: true, SignedIn: st.SignedIn}
}

func (m *liveMode) SetProxy(raw string) error {
	if err := m.proxy.Set(raw); err != nil {
		return err
	}
	m.overseasProxy.Store(strings.TrimSpace(raw) != "")
	return nil
}

func (m *liveMode) Trim() {
	m.dyPages.clear()
	m.hotPages.clear()
	m.areas.clear()
}

func (m *liveMode) Close() {
	m.hub.SignOutPandaLive()
	m.stopHot()
	m.dyPages.pending.Wait()
	m.hotPages.pending.Wait()
	m.apiClient.CloseIdleConnections()
	m.domesticClient.CloseIdleConnections()
}

// signDouyinWS signs Douyin live WebSocket X-MS-STUB -> X-Bogus using the
// paired desktop companion first, falling back to Android TV's WebView over
// NativeReverseBridge at https://live.douyin.com/robots.txt. If neither can
// sign, returning an error lets livehub fall back to LivePoll gracefully.
func (m *liveMode) signDouyinWS(ctx context.Context, _, _, stub string) (string, error) {
	stub = strings.TrimSpace(stub)
	if stub == "" {
		return "", errors.New("live: empty douyin ws stub")
	}
	stubJSON, _ := json.Marshal(stub)
	desktopJS := `const ac = window.byted_acrawler || window.BDMS;
if (!ac || typeof ac.frontierSign !== "function") return "";
const res = ac.frontierSign({ "X-MS-STUB": ` + string(stubJSON) + ` });
return (res && res["X-Bogus"]) ? String(res["X-Bogus"]) : "";`

	if o := m.e.companion(); o != nil {
		sctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		r, err := o.WebEval(sctx, "douyin", "eval", douyinSignPageURL, desktopJS)
		cancel()
		if err == nil {
			if sig := decodeQuotedString(r.Value); sig != "" {
				return sig, nil
			}
		}
	}

	if m.e.bridge == nil || !m.e.bridge.Connected() {
		return "", errNoBridge
	}
	bridgeJS := `const loadScript = (src) => new Promise((resolve, reject) => {
  const s = document.createElement("script");
  s.src = src;
  s.crossOrigin = "anonymous";
  s.onload = () => resolve(true);
  s.onerror = () => reject(new Error("webmssdk load failed"));
  (document.head || document.documentElement).appendChild(s);
});
let ac = window.byted_acrawler || window.BDMS;
if (!ac || typeof ac.frontierSign !== "function") {
  try {
    await loadScript("https://lf-c-flwb.bytetos.com/obj/rc-client-security/c-webmssdk/1.0.0.53/webmssdk.es5.js");
  } catch (_) {
    await loadScript("https://lf-c-flwb.bytetos.com/obj/rc-client-security/c-webmssdk/1.0.0.20/webmssdk.es5.js");
  }
  for (let i = 0; i < 40; i++) {
    ac = window.byted_acrawler || window.BDMS;
    if (ac && typeof ac.frontierSign === "function") break;
    await new Promise(r => setTimeout(r, 50));
  }
}
if (!ac || typeof ac.frontierSign !== "function") return "";
const res = ac.frontierSign({ "X-MS-STUB": ` + string(stubJSON) + ` });
return (res && res["X-Bogus"]) ? String(res["X-Bogus"]) : "";`

	sctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	r, err := bridgeEval(sctx, m.e.bridge, douyinSignPageURL, bridgeJS, true)
	if err != nil {
		return "", err
	}
	sig := decodeQuotedString(r.Value)
	if sig == "" {
		return "", errors.New("live: empty frontierSign result")
	}
	return sig, nil
}

func decodeQuotedString(raw []byte) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s)
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "null" || trimmed == `""` {
		return ""
	}
	return strings.Trim(trimmed, `"`)
}

func encodeLiveRoomID(p live.Platform, roomID string) string {
	return string(p) + ":" + strings.TrimSpace(roomID)
}

// The shared follow store can also contain channels playable only on desktop.
func isTVLivePlatform(p live.Platform) bool {
	return live.IsLivePlatform(p) && !live.IsDesktopOnly(p)
}

func isDesktopLiveInput(raw string) bool {
	if prefix, _, ok := strings.Cut(raw, ":"); ok {
		p := live.Platform(strings.ToLower(strings.TrimSpace(prefix)))
		if live.IsLivePlatform(p) {
			return live.IsDesktopOnly(p)
		}
	}
	return live.IsDesktopOnly(live.ParseInput(raw, "").Platform)
}

func parseLiveRoomID(id string) (live.Platform, string, error) {
	pRaw, rid, ok := strings.Cut(strings.TrimSpace(id), ":")
	if !ok {
		return "", "", errBadRequest("直播间 ID 格式无效：" + id)
	}
	p := live.Platform(strings.ToLower(strings.TrimSpace(pRaw)))
	rid = strings.TrimSpace(rid)
	if !isTVLivePlatform(p) || rid == "" || (p == live.PlatformPandaLive && !live.ValidPandaLiveID(rid)) {
		return "", "", errBadRequest("不支持的直播平台或房间号：" + id)
	}
	return p, rid, nil
}

func (m *liveMode) resolveRoomTarget(ctx context.Context, id string, extra map[string]any) (live.Platform, string, error) {
	if p, rid, err := parseLiveRoomID(id); err == nil {
		return p, rid, nil
	}
	candidates := []string{strings.TrimSpace(id)}
	if u, ok := extra["url"].(string); ok && strings.TrimSpace(u) != "" {
		candidates = append([]string{strings.TrimSpace(u)}, candidates...)
	}
	for _, raw := range candidates {
		if raw == "" {
			continue
		}
		parsed, err := m.hub.ResolveInput(ctx, raw, "")
		if err == nil && isPlayableParsedLive(parsed) {
			return parsed.Platform, parsed.RoomID, nil
		}
	}
	return "", "", errBadRequest("无法识别直播间：" + id)
}

func isPlayableParsedLive(p live.ParsedInput) bool {
	if !p.OK || !isTVLivePlatform(p.Platform) || strings.TrimSpace(p.RoomID) == "" {
		return false
	}
	if p.Platform == live.PlatformDouyin && strings.EqualFold(strings.TrimSpace(p.RoomID), "home") {
		return false
	}
	return true
}

func livePlatformLabel(p live.Platform) string {
	switch p {
	case live.PlatformHuya:
		return "虎牙"
	case live.PlatformDouyu:
		return "斗鱼"
	case live.PlatformBili:
		return "B站"
	case live.PlatformDouyin:
		return "抖音"
	case live.PlatformTwitch:
		return "Twitch"
	case live.PlatformPandaLive:
		return "PandaLive"
	case live.PlatformKick:
		return "Kick"
	case live.PlatformSOOP:
		return "SOOP"
	default:
		return string(p)
	}
}

func liveStateLabel(s live.LiveState) string {
	switch s {
	case live.StateLive:
		return "直播中"
	case live.StateReplay:
		return "轮播中"
	default:
		return "未开播"
	}
}

func liveStateRank(s live.LiveState) int {
	switch s {
	case live.StateLive:
		return 0
	case live.StateReplay:
		return 1
	case live.StateOffline:
		return 2
	default:
		return 3
	}
}

func liveBadge(p live.Platform, s live.LiveState) string {
	return fmt.Sprintf("[%s] %s", livePlatformLabel(p), liveStateLabel(s))
}

func normalizeLiveCoverURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "//") {
		return "https:" + raw
	}
	return raw
}

var liveDirectories = []struct {
	channel  string
	platform live.Platform
}{
	{liveChRecHuya, live.PlatformHuya}, {liveChRecDyu, live.PlatformDouyu},
	{liveChRecBili, live.PlatformBili}, {liveChRecDY, live.PlatformDouyin},
	{liveChRecTw, live.PlatformTwitch}, {liveChRecKick, live.PlatformKick},
	{liveChRecSOOP, live.PlatformSOOP}, {liveChRecPandaLive, live.PlatformPandaLive},
}

func (m *liveMode) Channels(context.Context) ([]ChannelTab, error) {
	tabs := []ChannelTab{{ID: liveChLive, Title: "关注", Kind: "live"}}
	for _, d := range liveDirectories {
		tabs = append(tabs, ChannelTab{ID: d.channel, Title: livePlatformLabel(d.platform), Kind: "live"})
	}
	if m.pandaLogin.file != "" {
		tabs = append(tabs,
			ChannelTab{ID: liveChPandaAdult, Title: "PandaLive 19+", Kind: "live"},
			ChannelTab{ID: liveChPandaFollowing, Title: "PandaLive 官网关注", Kind: "live"})
	}
	return tabs, nil
}

func (m *liveMode) followFilter() FilterGroup {
	filter := FilterGroup{Key: "follow", Label: "关注", Options: []FilterOption{{Value: liveChLive, Label: "开播中"}, {Value: liveChAll, Label: "全部关注"}}}
	if fs := m.hub.Follows(); fs != nil {
		channels := fs.List()
		populated := make(map[string]bool)
		for _, ch := range channels {
			if isTVLivePlatform(ch.Platform) && strings.TrimSpace(ch.Group) != "" && ch.Group != "全部" {
				populated[ch.Group] = true
			}
		}
		for _, g := range fs.Groups() {
			if g != "" && g != "全部" && populated[g] {
				filter.Options = append(filter.Options, FilterOption{Value: liveGroupPref + g, Label: g})
			}
		}
	}
	return filter
}

// Feed marks the rooms followed here, for a card's menu to unfollow one that
// is off the air, which never opens a player to do it in (#1958).
func (m *liveMode) Feed(ctx context.Context, q FeedQuery) (FeedPage, error) {
	page, err := m.feed(ctx, q)
	m.markFollowed(page.Items)
	return page, err
}

// markFollowed leaves out the rooms only a platform's account follows:
// unfollowing here does not reach the account.
func (m *liveMode) markFollowed(items []MediaCard) {
	fs := m.hub.Follows()
	if fs == nil || len(items) == 0 {
		return
	}
	followed := map[string]bool{}
	for _, ch := range fs.List() {
		followed[live.ChannelDedupKey(ch)] = true
	}
	for _, c := range items {
		p, rid, err := parseLiveRoomID(c.ID)
		if err == nil && followed[live.ChannelDedupKey(live.Channel{Platform: p, RoomID: rid})] {
			c.Extra["followed"] = true
		}
	}
}

func (m *liveMode) feed(ctx context.Context, q FeedQuery) (FeedPage, error) {
	ch := strings.TrimSpace(q.Channel)
	if ch == "" {
		ch = liveChLive
	}
	switch ch {
	case liveChRecPandaLive, liveChPandaAdult, liveChPandaFollowing:
		return m.feedPandaLive(ctx, ch, q)
	}
	for _, d := range liveDirectories {
		if ch == d.channel {
			return m.directory(ctx, d.platform, q)
		}
	}
	if ch == liveChLive {
		selected := q.Filter.Get("follow")
		group, grouped := strings.CutPrefix(selected, liveGroupPref)
		if !grouped {
			group = ""
		}
		if selected != liveChAll && group == "" {
			selected = liveChLive
		}
		page, err := m.feedFollowed(ctx, selected, group)
		page.Filters = []FilterGroup{m.followFilter()}
		return page, err
	}
	// Older clients can still request a saved follow tab directly.
	switch ch {
	case liveChAll, liveChHuya, liveChDouyu, liveChBili, liveChDouyin, liveChPandaLive, liveChTwitch, liveChKick, liveChSOOP:
		return m.feedFollowed(ctx, ch, "")
	default:
		if g, ok := strings.CutPrefix(ch, liveGroupPref); ok && g != "" {
			return m.feedFollowed(ctx, "", g)
		}
		if fs := m.hub.Follows(); fs != nil && slices.Contains(fs.Groups(), ch) {
			return m.feedFollowed(ctx, "", ch)
		}
		return FeedPage{}, errNotFound("未知直播频道：" + ch)
	}
}

// liveAreaFilters walks only the selected branch. A heading without rooms
// (Huya) opens its first child, as in the desktop hall.
func liveAreaFilters(nodes []live.Area, values url.Values) ([]FilterGroup, string) {
	var filters []FilterGroup
	var id string
	for len(nodes) > 0 {
		key := "area" + strconv.Itoa(len(filters))
		row := FilterGroup{Key: key, Label: "分类"}
		if len(filters) == 0 {
			row.Options = []FilterOption{{Label: "推荐"}}
		} else if id != "" {
			row.Options = []FilterOption{{Label: "全部"}}
		}
		var chosen *live.Area
		for i, node := range nodes {
			value := node.ID
			if value == "" {
				value = "group:" + node.Name
			}
			row.Options = append(row.Options, FilterOption{Value: value, Label: node.Name})
			if values.Get(key) == value {
				chosen = &nodes[i]
			}
		}
		if chosen == nil && len(filters) > 0 && id == "" {
			chosen = &nodes[0]
		}
		filters = append(filters, row)
		if chosen == nil {
			break
		}
		id, nodes = chosen.ID, chosen.Children
	}
	return filters, id
}

func (m *liveMode) directory(ctx context.Context, p live.Platform, q FeedQuery) (FeedPage, error) {
	areas, ok := m.areas.get(string(p))
	if !ok {
		areaCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
		defer cancel()
		var err error
		areas, err = m.hub.Areas(areaCtx, p)
		if err == nil {
			m.areas.put(string(p), areas)
		} else if q.Filter.Get("area0") != "" {
			return FeedPage{}, err
		}
	}
	filters, id := liveAreaFilters(areas, q.Filter)
	var page FeedPage
	var err error
	switch {
	case id == "" && p == live.PlatformBili:
		page, err = m.feedRecBili(ctx, q.Cursor)
	case id == "" && p == live.PlatformDouyin:
		page, err = m.feedRecDouyin(ctx, q.Cursor)
	default:
		page, err = m.feedHot(ctx, p, id, q.Cursor)
	}
	if errors.Is(err, live.ErrAdultLogin) { // the tabs stay, to go back by
		return FeedPage{Items: []MediaCard{}, Filters: filters, ItemsError: ErrNeedLogin(err.Error())}, nil
	}
	var said *Error
	if live.Overseas(p) && err != nil && !errors.As(err, &said) && ctx.Err() == nil {
		return page, ErrNeedProxy("连不上 " + livePlatformLabel(p) + "，请检查设置里的海外代理")
	}
	page.Filters = filters
	return page, err
}

func (m *liveMode) feedHot(ctx context.Context, p live.Platform, area, cursor string) (FeedPage, error) {
	rooms, next, err := m.hotPages.page(ctx, "hot_"+string(p)+":"+area, cursor, func() dy.Pager[live.SearchRoom] {
		if area != "" {
			return m.hub.AreaRooms(m.hotCtx, p, area)
		}
		return m.hub.Hot(m.hotCtx, p)
	})
	if err != nil {
		return FeedPage{}, err
	}
	items := make([]MediaCard, 0, len(rooms))
	for _, r := range rooms {
		c := m.searchRoomCard(r)
		group := livePlatformLabel(p) + "热门"
		if area != "" {
			group = firstNonEmptyString(r.Category, livePlatformLabel(p))
		}
		c.Extra["group"] = group
		items = append(items, c)
	}
	return FeedPage{Items: items, NextCursor: next, HasMore: next != ""}, nil
}

func (m *liveMode) feedRecBili(ctx context.Context, cursor string) (FeedPage, error) {
	if m.bili == nil {
		return FeedPage{Items: []MediaCard{}}, nil
	}
	page := max(1, adaptAtoi(cursor))
	rooms, more, err := m.bili.LiveRecommend(ctx, page)
	if err != nil {
		return FeedPage{}, err
	}
	items := make([]MediaCard, 0, len(rooms))
	for _, r := range rooms {
		if r.RoomID <= 0 {
			continue
		}
		items = append(items, m.biliRoomCard(r))
	}
	out := FeedPage{Items: items}
	if more {
		out.NextCursor, out.HasMore = strconv.Itoa(page+1), true
	}
	return out, nil
}

func (m *liveMode) feedRecDouyin(ctx context.Context, cursor string) (FeedPage, error) {
	if m.dy == nil {
		return FeedPage{Items: []MediaCard{}}, nil
	}
	vs, next, err := m.dyPages.page(ctx, "rec_dy", cursor, m.dy.LiveRooms)
	if err != nil {
		return FeedPage{}, dyErr(err)
	}
	items := make([]MediaCard, 0, len(vs))
	for _, v := range vs {
		if c, ok := m.douyinVideoLiveCard(v); ok {
			items = append(items, c)
		}
	}
	return FeedPage{Items: items, NextCursor: next, HasMore: next != ""}, nil
}

func liveTabMatchesPlatform(tab string, p live.Platform) bool {
	switch tab {
	case liveChHuya:
		return p == live.PlatformHuya
	case liveChDouyu:
		return p == live.PlatformDouyu
	case liveChBili:
		return p == live.PlatformBili
	case liveChDouyin:
		return p == live.PlatformDouyin
	case liveChTwitch:
		return p == live.PlatformTwitch
	case liveChKick:
		return p == live.PlatformKick
	case liveChSOOP:
		return p == live.PlatformSOOP
	default:
		return !live.IsLivePlatform(live.Platform(tab)) || p == live.Platform(tab)
	}
}

func (m *liveMode) feedFollowed(ctx context.Context, tab, group string) (FeedPage, error) {
	var all []live.Channel
	var groups []string
	if fs := m.hub.Follows(); fs != nil {
		all = fs.List()
		groups = fs.Groups()
	}
	filtered := make([]live.Channel, 0, len(all))
	for _, ch := range all {
		if !isTVLivePlatform(ch.Platform) {
			continue
		}
		if group != "" && ch.Group != group {
			continue
		}
		if !liveTabMatchesPlatform(tab, ch.Platform) {
			continue
		}
		filtered = append(filtered, ch)
	}
	wantAccountFollows := m.hub != nil
	if len(filtered) == 0 && !wantAccountFollows {
		return FeedPage{Items: []MediaCard{}}, nil
	}

	if slices.ContainsFunc(filtered, func(ch live.Channel) bool { return ch.Platform == live.PlatformPandaLive }) {
		_ = m.restorePandaLive(ctx)
	}
	var (
		statuses map[string]live.RoomStatus
		acctRes  []live.AccountFollows
		wg       sync.WaitGroup
	)
	if len(filtered) > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			statuses = m.hub.CheckStatuses(ctx, filtered)
		}()
	}
	if wantAccountFollows {
		wg.Add(1)
		go func() {
			defer wg.Done()
			acctRes = m.hub.AccountFollows(ctx)
		}()
	}
	wg.Wait()

	key := func(p live.Platform, roomID string) string {
		return live.ChannelDedupKey(live.Channel{Platform: p, RoomID: roomID})
	}
	acctByKey := map[string]live.RoomStatus{}
	for _, af := range acctRes {
		if af.Sync != live.FollowSynced {
			continue
		}
		for _, st := range af.Rooms {
			rid := strings.TrimSpace(st.RoomID)
			if !isTVLivePlatform(st.Platform) || rid == "" {
				continue
			}
			if st.State == "" {
				st.State = live.StateLive
			}
			acctByKey[key(st.Platform, rid)] = st
			if realID := strings.TrimSpace(st.RealRoomID); realID != "" {
				acctByKey[key(st.Platform, realID)] = st
			}
		}
	}

	have := make(map[string]bool, len(all)*2)
	for _, ch := range all {
		if !isTVLivePlatform(ch.Platform) {
			continue
		}
		have[key(ch.Platform, ch.RoomID)] = true
		st, ok := statuses[ch.ID]
		if !ok {
			st = statuses[encodeLiveRoomID(ch.Platform, ch.RoomID)]
		}
		if realID := strings.TrimSpace(st.RealRoomID); realID != "" {
			have[key(ch.Platform, realID)] = true
		}
	}

	type entry struct {
		ch live.Channel
		st live.RoomStatus
	}
	entries := make([]entry, 0, len(filtered))
	for _, ch := range filtered {
		st, ok := statuses[ch.ID]
		if !ok {
			st = statuses[encodeLiveRoomID(ch.Platform, ch.RoomID)]
		}
		if st.Platform == "" {
			st = live.RoomStatus{Platform: ch.Platform, RoomID: ch.RoomID, State: live.StateOffline}
		}
		if st.State == live.StateUnknown {
			if ast, ok := acctByKey[key(ch.Platform, ch.RoomID)]; ok {
				st = ast
			}
		}
		if tab == liveChLive && st.State != live.StateLive {
			continue
		}
		entries = append(entries, entry{ch: ch, st: st})
	}

	for _, af := range acctRes {
		if af.Sync != live.FollowSynced {
			continue
		}
		for _, st := range af.Rooms {
			rid := strings.TrimSpace(st.RoomID)
			if !isTVLivePlatform(st.Platform) || rid == "" || !liveTabMatchesPlatform(tab, st.Platform) {
				continue
			}
			if st.State == "" {
				st.State = live.StateLive
			}
			if tab == liveChLive && st.State != live.StateLive {
				continue
			}
			k := key(st.Platform, rid)
			realKey := ""
			if realID := strings.TrimSpace(st.RealRoomID); realID != "" {
				realKey = key(st.Platform, realID)
			}
			if have[k] || (realKey != "" && have[realKey]) {
				continue
			}
			matchedGroup := firstNonEmptyString(live.MatchGroup(st.Category, st.Title, st.Anchor, groups), "综合")
			if group != "" && matchedGroup != group {
				continue
			}
			have[k] = true
			if realKey != "" {
				have[realKey] = true
			}
			ch := live.Channel{
				FromAccount: true,
				Platform:    st.Platform,
				RoomID:      rid,
				Name:        firstNonEmptyString(st.Anchor, st.Title, livePlatformLabel(st.Platform)+" "+rid),
				Group:       matchedGroup,
				URL:         live.CanonicalURL(st.Platform, rid),
			}
			entries = append(entries, entry{ch: ch, st: st})
		}
	}

	slices.SortStableFunc(entries, func(a, b entry) int {
		if ra, rb := liveStateRank(a.st.State), liveStateRank(b.st.State); ra != rb {
			return ra - rb
		}
		if a.ch.Pinned != b.ch.Pinned {
			if a.ch.Pinned {
				return -1
			}
			return 1
		}
		return 0
	})

	items := make([]MediaCard, 0, len(entries))
	for _, ent := range entries {
		ch := ent.ch
		items = append(items, m.statusCard(ch.Platform, ch.RoomID, ent.st, &ch))
	}
	return FeedPage{Items: items}, nil
}

func (m *liveMode) statusCard(p live.Platform, roomID string, st live.RoomStatus, ch *live.Channel) MediaCard {
	rid := strings.TrimSpace(roomID)
	if rid == "" {
		rid = strings.TrimSpace(st.RoomID)
	}
	var chName, chGroup string
	var remarkLocked bool
	if ch != nil {
		chName = strings.TrimSpace(ch.Name)
		chGroup = strings.TrimSpace(ch.Group)
		remarkLocked = ch.RemarkLocked
	}
	author := firstNonEmptyString(st.Anchor, chName, livePlatformLabel(p)+" "+rid)
	if remarkLocked && chName != "" {
		author = chName
	}
	title := firstNonEmptyString(st.Title, chName, author)
	sub := firstNonEmptyString(st.Category, chGroup)
	rawCover := normalizeLiveCoverURL(firstNonEmptyString(st.Cover, st.Avatar))
	state := st.State
	if state == "" {
		state = live.StateOffline
	}
	extra := map[string]any{
		"platform":   string(p),
		"roomId":     rid,
		"state":      string(state),
		"liveStatus": string(state),
	}
	if chGroup != "" {
		extra["group"] = chGroup
	}
	if rawCover != "" {
		extra["rawCover"] = rawCover
	}
	m.addAvatar(extra, st.Avatar)
	badge := liveBadge(p, state)
	if p == live.PlatformPandaLive {
		extra["pandaLocal"] = ch != nil
		extra["avatar"] = m.e.ImageURL(ModeLive, normalizeLiveCoverURL(st.Avatar))
		extra["isAdult"] = st.IsAdult
		if state == live.StateLive && st.PandaReplay {
			extra["pandaReplay"] = true
		} else if state == live.StateLive && pandalive.ReplayHint(st.Title) != "" {
			extra["pandaReplayHint"] = true
		}
		if !st.StartedAt.IsZero() {
			extra["startedAt"] = st.StartedAt
		}
		if st.PandaRoomType != "" {
			extra["pandaRoomType"] = string(st.PandaRoomType)
		}
		if st.PasswordRequired {
			extra["passwordRequired"] = true
		}
		if st.IsAdult {
			badge += " 19+"
		}
	}
	return MediaCard{
		Source:      ModeLive,
		ID:          encodeLiveRoomID(p, rid),
		Title:       title,
		Subtitle:    sub,
		Author:      author,
		Cover:       m.e.ImageURL(ModeLive, rawCover),
		CoverFormat: "auto",
		Aspect:      Aspect16x9,
		Badge:       badge,
		IsLive:      state == live.StateLive,
		Extra:       extra,
	}
}

func (m *liveMode) pandaSearchCard(r live.SearchRoom) MediaCard {
	card := m.statusCard(r.Platform, r.RoomID, live.RoomStatus{
		PandaRoomType: r.PandaRoomType,
		PandaReplay:   r.PandaReplay,
		Title:         r.Title, Anchor: r.Anchor, Category: r.Category,
		Cover: r.Cover, Avatar: r.Avatar, State: r.State, IsAdult: r.IsAdult, PasswordRequired: r.PasswordRequired, StartedAt: r.StartedAt,
	}, nil)
	if r.Platform == live.PlatformPandaLive {
		card.Extra["pandaLocal"], _ = m.findFollowed(r.Platform, r.RoomID)
		card.Extra["online"] = r.Online
		if r.Locked {
			card.Extra["locked"] = true
			card.Title, card.Author = "19+ 直播 · 需在官网完成年龄验证", "PandaLive"
		}
	}
	return card
}

// addAvatar puts the host's avatar on a room's card, where the platform gave one.
func (m *liveMode) addAvatar(extra map[string]any, raw string) {
	if u := normalizeLiveCoverURL(raw); u != "" {
		extra["authorAvatar"] = m.e.ImageURL(ModeLive, u)
	}
}

func (m *liveMode) biliRoomCard(r bili.LiveRoom) MediaCard {
	rid := strconv.FormatInt(r.RoomID, 10)
	cover := normalizeLiveCoverURL(firstNonEmptyString(r.Cover, r.Face))
	sub := strings.TrimSpace(r.AreaName)
	if r.Online > 0 {
		sub = strings.TrimPrefix(sub+" · "+adaptCount(r.Online)+"人气", " · ")
	}
	state := live.StateOffline
	switch r.LiveStatus {
	case 1:
		state = live.StateLive
	case 2:
		state = live.StateReplay
	}
	extra := map[string]any{
		"platform":   "bilibili",
		"roomId":     rid,
		"state":      string(state),
		"liveStatus": string(state),
		"group":      "B站热门",
	}
	m.addAvatar(extra, r.Face)
	return MediaCard{
		Source:      ModeLive,
		ID:          encodeLiveRoomID(live.PlatformBili, rid),
		Title:       firstNonEmptyString(r.Title, r.UName, "B站 "+rid),
		Subtitle:    sub,
		Author:      r.UName,
		AuthorID:    adaptID(r.UID),
		Cover:       m.e.ImageURL(ModeLive, cover),
		CoverFormat: "auto",
		Aspect:      Aspect16x9,
		Badge:       liveBadge(live.PlatformBili, state),
		IsLive:      state == live.StateLive,
		Extra:       extra,
	}
}

func (m *liveMode) douyinVideoLiveCard(v dy.Video) (MediaCard, bool) {
	if v.Live == nil {
		return MediaCard{}, false
	}
	webRID := strings.TrimSpace(firstNonEmptyString(v.Live.WebRID, v.Live.RoomID))
	if webRID == "" {
		return MediaCard{}, false
	}
	cover := normalizeLiveCoverURL(firstNonEmptyString(v.Cover, v.Avatar))
	state := live.StateLive
	if v.Live.Ended {
		state = live.StateOffline
	}
	extra := map[string]any{
		"platform":   "douyin",
		"roomId":     webRID,
		"state":      string(state),
		"liveStatus": string(state),
		"group":      "抖音热门",
	}
	m.addAvatar(extra, v.Avatar)
	return MediaCard{
		Source:      ModeLive,
		ID:          encodeLiveRoomID(live.PlatformDouyin, webRID),
		Title:       firstNonEmptyString(v.Desc, v.Author, "抖音 "+webRID),
		Subtitle:    "抖音直播",
		Author:      v.Author,
		AuthorID:    v.AuthorUID,
		Cover:       m.e.ImageURL(ModeLive, cover),
		CoverFormat: "auto",
		Aspect:      Aspect16x9,
		Badge:       liveBadge(live.PlatformDouyin, state),
		IsLive:      state == live.StateLive,
		Extra:       extra,
	}, true
}

func (m *liveMode) searchRoomCard(r live.SearchRoom) MediaCard {
	if r.Platform == live.PlatformPandaLive {
		return m.pandaSearchCard(r)
	}
	rid := strings.TrimSpace(r.RoomID)
	author := firstNonEmptyString(r.Anchor, livePlatformLabel(r.Platform)+" "+rid)
	title := firstNonEmptyString(r.Title, author)
	sub := strings.TrimSpace(r.Category)
	if r.IsAdult {
		sub = strings.TrimSuffix("19+ · "+sub, " · ")
	}
	if hot := strings.TrimSpace(r.OnlineText); hot != "" {
		if !strings.HasSuffix(hot, "人气") {
			hot += "人气"
		}
		sub = strings.TrimPrefix(sub+" · "+hot, " · ")
	} else if r.Online > 0 {
		sub = strings.TrimPrefix(sub+" · "+adaptCount(r.Online)+"人气", " · ")
	}
	rawCover := normalizeLiveCoverURL(firstNonEmptyString(r.Cover, r.Avatar))
	state := r.State
	if state == "" {
		state = live.StateOffline
	}
	extra := map[string]any{
		"platform":   string(r.Platform),
		"roomId":     rid,
		"state":      string(state),
		"liveStatus": string(state),
	}
	if rawCover != "" {
		extra["rawCover"] = rawCover
	}
	m.addAvatar(extra, r.Avatar)
	return MediaCard{
		Source:      ModeLive,
		ID:          encodeLiveRoomID(r.Platform, rid),
		Title:       title,
		Subtitle:    sub,
		Author:      author,
		Cover:       m.e.ImageURL(ModeLive, rawCover),
		CoverFormat: "auto",
		Aspect:      Aspect16x9,
		Badge:       liveBadge(r.Platform, state),
		IsLive:      state == live.StateLive,
		Extra:       extra,
	}
}

func (m *liveMode) Search(ctx context.Context, q, cursor string) (SearchSection, error) {
	sec, err := m.search(ctx, q, cursor)
	m.markFollowed(sec.Items)
	return sec, err
}

func (m *liveMode) search(ctx context.Context, q, cursor string) (SearchSection, error) {
	q = strings.TrimSpace(q)
	if q == "" || isDesktopLiveInput(q) {
		return SearchSection{Source: ModeLive, Label: modeMeta[ModeLive].Label, Items: []MediaCard{}}, nil
	}

	seen := map[string]bool{}
	var items []MediaCard
	appendCard := func(c MediaCard) {
		key := strings.ToLower(strings.TrimSpace(c.ID))
		if key == "" || seen[key] {
			return
		}
		seen[key] = true
		items = append(items, c)
	}

	// 1. Direct room URL, share text, or prefixed ID (hy:660000, 斗鱼9999, v.douyin.com/...).
	if cursor == "" {
		if p, rid, perr := parseLiveRoomID(q); perr == nil {
			if p == live.PlatformPandaLive {
				_ = m.restorePandaLive(ctx)
			}
			st, err := m.hub.CheckStatus(ctx, p, rid)
			if err != nil {
				st = live.RoomStatus{Platform: p, RoomID: rid, State: live.StateUnknown}
			}
			_, ch := m.findFollowed(p, rid)
			appendCard(m.statusCard(p, rid, st, ch))
			return SearchSection{Source: ModeLive, Label: modeMeta[ModeLive].Label, Items: items}, nil
		}
		if parsed, err := m.hub.ResolveInput(ctx, q, ""); err == nil && isPlayableParsedLive(parsed) {
			if parsed.Platform == live.PlatformPandaLive {
				_ = m.restorePandaLive(ctx)
			}
			st, serr := m.hub.CheckStatus(ctx, parsed.Platform, parsed.RoomID)
			if serr != nil {
				st = live.RoomStatus{
					Platform: parsed.Platform,
					RoomID:   parsed.RoomID,
					Title:    parsed.SuggestedName,
					Anchor:   parsed.SuggestedName,
					Category: parsed.SuggestedCategory,
					State:    live.StateUnknown,
				}
			} else if st.Title == "" && parsed.SuggestedName != "" {
				st.Title = parsed.SuggestedName
			}
			_, ch := m.findFollowed(parsed.Platform, parsed.RoomID)
			appendCard(m.statusCard(parsed.Platform, parsed.RoomID, st, ch))
			return SearchSection{Source: ModeLive, Label: modeMeta[ModeLive].Label, Items: items}, nil
		}

		// Include matching followed streamers at the top of page 1.
		if fs := m.hub.Follows(); fs != nil {
			qLower := strings.ToLower(q)
			var matched []live.Channel
			for _, ch := range fs.List() {
				if !isTVLivePlatform(ch.Platform) {
					continue
				}
				if strings.Contains(strings.ToLower(ch.Name), qLower) ||
					strings.Contains(strings.ToLower(ch.RoomID), qLower) ||
					strings.Contains(strings.ToLower(ch.Group), qLower) {
					matched = append(matched, ch)
				}
			}
			if len(matched) > 0 {
				sts := m.hub.CheckStatuses(ctx, matched)
				for _, ch := range matched {
					chCopy := ch
					st := sts[ch.ID]
					if st.Platform == "" {
						st = live.RoomStatus{Platform: ch.Platform, RoomID: ch.RoomID, State: live.StateUnknown}
					}
					appendCard(m.statusCard(ch.Platform, ch.RoomID, st, &chCopy))
				}
			}
		}
	}

	// 2. Concurrent keyword search across Bilibili, Douyin, and livehub providers
	// (Huya, Douyu, plus Twitch while it can be reached, by proxy or not) on page 1;
	// subsequent pages continue paging Bilibili and Douyin without repeating hub results.
	page, dyCursor := parseLiveSearchCursor(cursor)
	var (
		wg          sync.WaitGroup
		biliQueried bool
		biliList    []bili.LiveRoom
		biliMore    bool
		biliErr     error
		dyQueried   bool
		dyList      []dy.Video
		dyNext      string
		dySearch    error
		hubLists    [][]live.SearchRoom
		hubErrs     []error
		pandaList   []live.SearchRoom
		pandaErr    error
	)

	if m.bili != nil && (cursor == "" || page > 0) {
		biliQueried = true
		bPage := max(1, page)
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					biliErr = fmt.Errorf("bili search unavailable: %v", r)
				}
			}()
			biliList, biliMore, biliErr = m.bili.SearchLive(ctx, q, bPage)
		}()
	}

	if m.dy != nil && (cursor == "" || dyCursor != "") {
		dyQueried = true
		wg.Add(1)
		go func() {
			defer wg.Done()
			dyList, dyNext, dySearch = m.dyPages.page(ctx, "live_search:"+q, dyCursor, func() dy.Pager[dy.Video] {
				return m.dy.SearchLive(q)
			})
		}()
	}

	if cursor == "" && m.hub != nil {
		wg.Go(func() {
			// Keep the other results available if the overseas API is unreachable.
			searchCtx, cancel := context.WithTimeout(ctx, searchTimeout/2)
			defer cancel()
			if m.pandaLogin.file != "" {
				_ = m.restorePandaLive(searchCtx)
				pandaList, _, pandaErr = m.pandaProvider().Catalog(searchCtx, q, 1)
			} else {
				pandaList, pandaErr = m.hub.Search(searchCtx, q, live.PlatformPandaLive)
			}
		})
	}
	if cursor == "" && m.hub != nil {
		hubPlatforms := []live.Platform{live.PlatformHuya, live.PlatformDouyu}
		if m.overseasProxy.Load() || m.hub.TwitchReachable() {
			hubPlatforms = append(hubPlatforms, live.PlatformTwitch)
		}
		if m.overseasProxy.Load() || m.hub.KickReachable() {
			hubPlatforms = append(hubPlatforms, live.PlatformKick)
		}
		if m.overseasProxy.Load() || m.hub.SOOPReachable() {
			hubPlatforms = append(hubPlatforms, live.PlatformSOOP)
		}
		hubLists = make([][]live.SearchRoom, len(hubPlatforms))
		hubErrs = make([]error, len(hubPlatforms))
		for i, plat := range hubPlatforms {
			wg.Add(1)
			go func(idx int, p live.Platform) {
				defer wg.Done()
				pctx := ctx
				var cancel context.CancelFunc
				if live.Overseas(p) {
					pctx, cancel = context.WithTimeout(ctx, 3*time.Second)
					defer cancel()
				}
				hubLists[idx], hubErrs[idx] = m.hub.Search(pctx, q, p)
			}(i, plat)
		}
	}

	wg.Wait()

	type searchCard struct {
		card  MediaCard
		state live.LiveState
	}
	streams := make([][]searchCard, 0, 2+len(hubLists))
	if len(biliList) > 0 {
		bCards := make([]searchCard, 0, len(biliList))
		for _, r := range biliList {
			if r.RoomID <= 0 {
				continue
			}
			st := live.StateOffline
			switch r.LiveStatus {
			case 1:
				st = live.StateLive
			case 2:
				st = live.StateReplay
			}
			bCards = append(bCards, searchCard{card: m.biliRoomCard(r), state: st})
		}
		if len(bCards) > 0 {
			streams = append(streams, bCards)
		}
	}
	if len(dyList) > 0 {
		dCards := make([]searchCard, 0, len(dyList))
		for _, v := range dyList {
			if c, ok := m.douyinVideoLiveCard(v); ok {
				st := live.StateLive
				if v.Live.Ended {
					st = live.StateOffline
				}
				dCards = append(dCards, searchCard{card: c, state: st})
			}
		}
		if len(dCards) > 0 {
			streams = append(streams, dCards)
		}
	}
	hubLists = append(hubLists, pandaList)
	for _, list := range hubLists {
		if len(list) == 0 {
			continue
		}
		hCards := make([]searchCard, 0, len(list))
		for _, r := range list {
			if !isTVLivePlatform(r.Platform) || strings.TrimSpace(r.RoomID) == "" {
				continue
			}
			hCards = append(hCards, searchCard{card: m.searchRoomCard(r), state: r.State})
		}
		if len(hCards) > 0 {
			streams = append(streams, hCards)
		}
	}

	var liveCards, otherCards []MediaCard
	maxLen := 0
	for _, s := range streams {
		if len(s) > maxLen {
			maxLen = len(s)
		}
	}
	for col := range maxLen {
		for _, s := range streams {
			if col >= len(s) {
				continue
			}
			sc := s[col]
			if sc.state == live.StateLive || sc.state == live.StateReplay {
				liveCards = append(liveCards, sc.card)
			} else {
				otherCards = append(otherCards, sc.card)
			}
		}
	}
	for _, c := range liveCards {
		appendCard(c)
	}
	for _, c := range otherCards {
		appendCard(c)
	}

	queried := 0
	failed := 0
	var firstErr error
	recordErr := func(err error) {
		if err != nil {
			failed++
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	if biliQueried {
		queried++
		recordErr(biliErr)
	}
	if dyQueried {
		queried++
		recordErr(dySearch)
	}
	if cursor == "" && m.hub != nil {
		queried++
		recordErr(pandaErr)
	}
	for _, err := range hubErrs {
		queried++
		recordErr(err)
	}
	if len(items) == 0 && queried > 0 && failed == queried {
		return SearchSection{}, firstErr
	}
	if items == nil {
		items = []MediaCard{}
	}

	var nextPage int
	if biliMore {
		nextPage = max(1, page) + 1
	}
	return SearchSection{
		Source:     ModeLive,
		Label:      modeMeta[ModeLive].Label,
		Items:      items,
		NextCursor: encodeLiveSearchCursor(nextPage, dyNext),
	}, nil
}

func parseLiveSearchCursor(cursor string) (biliPage int, dyCursor string) {
	cursor = strings.TrimSpace(cursor)
	if cursor == "" {
		return 1, ""
	}
	bPart, dPart, ok := strings.Cut(cursor, "|")
	if !ok {
		return adaptAtoi(cursor), ""
	}
	return adaptAtoi(bPart), dPart
}

func encodeLiveSearchCursor(biliPage int, dyCursor string) string {
	if biliPage <= 0 && dyCursor == "" {
		return ""
	}
	var bStr string
	if biliPage > 0 {
		bStr = strconv.Itoa(biliPage)
	}
	return bStr + "|" + dyCursor
}

func (m *liveMode) findFollowed(p live.Platform, roomID string) (bool, *live.Channel) {
	fs := m.hub.Follows()
	if fs == nil {
		return false, nil
	}
	if ch, ok := fs.FindRoom(p, roomID); ok {
		return true, &ch
	}
	return false, nil
}

func (m *liveMode) Detail(ctx context.Context, dq DetailQuery) (Detail, error) {
	p, rid, err := m.resolveRoomTarget(ctx, dq.ID, dq.Extra)
	if err != nil {
		return Detail{}, err
	}
	followed, ch := m.findFollowed(p, rid)
	if p == live.PlatformPandaLive {
		_ = m.restorePandaLive(ctx)
		if dq.Extra["pandaProfile"] == true {
			q, err := m.hub.PandaLiveProfile(ctx, rid)
			if err != nil {
				return Detail{}, pandaWebError(err)
			}
			q.Avatar = m.e.ImageURL(ModeLive, normalizeLiveCoverURL(q.Avatar))
			return Detail{Card: MediaCard{Source: ModeLive, ID: "pandalive:" + rid, Title: q.Nick, Author: q.Nick, Extra: map[string]any{"pandaProfile": q, "pandaLocal": followed}}}, nil
		}
	}
	st, serr := m.hub.CheckStatus(ctx, p, rid)
	if serr != nil {
		if p == live.PlatformPandaLive {
			return Detail{}, pandaWebError(serr)
		}
		if !followed {
			return Detail{}, ErrUpstream(serr)
		}
		st = live.RoomStatus{Platform: p, RoomID: rid, State: live.StateOffline}
	}
	card := m.statusCard(p, rid, st, ch)

	var tags []string
	for _, t := range []string{livePlatformLabel(p), strings.TrimSpace(st.Category)} {
		if t != "" && !slices.Contains(tags, t) {
			tags = append(tags, t)
		}
	}
	if ch != nil && ch.Group != "" && !slices.Contains(tags, ch.Group) {
		tags = append(tags, ch.Group)
	}

	var descParts []string
	if card.Author != "" {
		descParts = append(descParts, "主播："+card.Author)
	}
	if st.Category != "" {
		descParts = append(descParts, "分区："+st.Category)
	}
	descParts = append(descParts, "房间号："+rid, "状态："+liveStateLabel(st.State))

	var actors []string
	if card.Author != "" {
		actors = []string{card.Author}
	}

	return Detail{
		Card:        card,
		Description: strings.Join(descParts, " · "),
		Tags:        tags,
		Area:        livePlatformLabel(p),
		Actors:      actors,
		Routes: []Route{{
			ID:   "live",
			Name: livePlatformLabel(p) + "直播",
			Episodes: []Episode{{
				Index: 0,
				ID:    card.ID,
				Title: firstNonEmptyString(st.Title, "进入直播间"),
				Extra: map[string]any{},
			}},
		}},
		Related:   []MediaCard{},
		CanFollow: true,
		Followed:  followed,
	}, nil
}

func (m *liveMode) Interact(ctx context.Context, in Interaction) (PlayActions, error) {
	switch in.Action {
	case "panda_local_status", pandalive.BookmarkStatus, pandalive.BookmarkAdd, pandalive.BookmarkRemove:
		p, rid, err := parseLiveRoomID(in.ID)
		if err != nil || p != live.PlatformPandaLive || !live.ValidPandaLiveID(rid) {
			return PlayActions{}, errBadRequest("PandaLive 主播 ID 无效")
		}
		if in.Action == "panda_local_status" {
			// A cached card may be out of date. Checking a server subscription
			// must never contact the platform or require a PandaLive account.
			followed, _ := m.findFollowed(p, rid)
			return PlayActions{CanFollow: m.hub.Follows() != nil, Followed: followed}, nil
		}
		if err := m.restorePandaLive(ctx); err != nil {
			return PlayActions{}, err
		}
		followed, err := m.hub.PandaLiveBookmark(ctx, rid, in.Action)
		if err != nil {
			return PlayActions{}, pandaWebError(err)
		}
		return PlayActions{CanFollow: true, Followed: followed}, nil
	}
	if in.Action != "follow" && in.Action != "collect" {
		return PlayActions{}, ErrUnsupported("聚合直播仅支持关注/取消关注主播")
	}
	fs := m.hub.Follows()
	if fs == nil {
		return PlayActions{}, ErrUnsupported("关注存储未初始化")
	}
	p, rid, err := parseLiveRoomID(in.ID)
	if err != nil {
		return PlayActions{}, err
	}
	if in.On {
		st, _ := m.hub.CheckStatus(ctx, p, rid)
		name := firstNonEmptyString(st.Anchor, st.Title, livePlatformLabel(p)+" "+rid)
		groups := fs.Groups()
		group := live.MatchGroup(st.Category, st.Title, name, groups)
		if group == "" {
			group = live.FallbackGroup(groups)
		}
		if _, _, err := fs.Add(live.Channel{
			Platform: p,
			RoomID:   rid,
			Name:     name,
			Group:    group,
			URL:      live.CanonicalURL(p, rid),
		}); err != nil {
			return PlayActions{}, err
		}
		return PlayActions{CanFollow: true, Followed: true}, nil
	}

	targetKey := live.ChannelDedupKey(live.Channel{Platform: p, RoomID: rid})
	for _, ch := range fs.List() {
		if live.ChannelDedupKey(ch) == targetKey {
			if _, err := fs.Remove(ch.ID); err != nil {
				return PlayActions{}, err
			}
		}
	}
	return PlayActions{CanFollow: true, Followed: false}, nil
}

func h264FallbackRouteID(lineID string) string {
	if strings.TrimSpace(lineID) == "" {
		return liveH264RouteID
	}
	return liveH264RoutePrefix + strings.TrimSpace(lineID)
}

func parseRequestedLiveRoute(routeID string) (lineID string, preferH264Fallback bool) {
	r := strings.TrimSpace(routeID)
	switch {
	case r == "" || r == "live":
		return "", false
	case r == liveH264RouteID:
		return "", true
	case strings.HasPrefix(r, liveH264RoutePrefix):
		return strings.TrimPrefix(r, liveH264RoutePrefix), true
	default:
		return r, false
	}
}

func (m *liveMode) Play(ctx context.Context, scope *PlayScope, req PlayRequest) (PlaySession, error) {
	p, rid, err := m.resolveRoomTarget(ctx, req.ID, req.Extra)
	if err != nil {
		return PlaySession{}, err
	}
	lineID, useH264Fallback := parseRequestedLiveRoute(req.RouteID)
	var pandaSession context.Context
	if p == live.PlatformPandaLive {
		_ = m.restorePandaLive(ctx)
		pandaSession = m.pandaProvider().SessionContext()
		ctx = pandalive.WithAdmission(ctx, scope.pandaOwner, req.PandaConfirm)
		if req.PandaPassword != "" {
			ctx = pandalive.WithRoomPassword(ctx, rid, req.PandaPassword)
		}
		grant := new(pandalive.ChatGrant)
		ctx = pandalive.WithChatGrant(ctx, grant)
		scope.pandaChat = grant
	}
	plan, err := m.hub.ResolveStream(ctx, live.StreamRequest{
		Platform:     p,
		RoomID:       rid,
		QualityID:    strings.TrimSpace(req.Quality),
		LineID:       lineID,
		AutoHighest:  strings.TrimSpace(req.Quality) == "",
		SupportsHEVC: !media.NoHEVC(),
	})
	if err != nil {
		if p == live.PlatformPandaLive {
			return PlaySession{}, pandaWebError(err)
		}
		return PlaySession{}, ErrUpstream(err)
	}

	var activeLine live.Line
	for _, l := range plan.Lines {
		if l.Active {
			activeLine = l
			break
		}
	}
	if activeLine.ID == "" && len(plan.Lines) > 0 {
		activeLine = plan.Lines[0]
	}

	fallbackURL := strings.TrimSpace(plan.FlvFallbackURL)
	if fallbackURL == "" && activeLine.FallbackURL != "" {
		fallbackURL = strings.TrimSpace(activeLine.FallbackURL)
	}
	hasDistinctH264Fallback := fallbackURL != ""
	if hasDistinctH264Fallback {
		for _, l := range plan.Lines {
			if strings.TrimSpace(l.URL) == fallbackURL {
				hasDistinctH264Fallback = false
				break
			}
		}
	}

	var streamURL string
	if useH264Fallback && fallbackURL != "" {
		streamURL = fallbackURL
	} else {
		streamURL = strings.TrimSpace(activeLine.URL)
		if streamURL == "" {
			streamURL = firstNonEmptyString(plan.FlvURL, plan.FlvFallbackURL, plan.HlsURL)
		}
	}
	if plan.State != live.StateLive || streamURL == "" {
		return PlaySession{}, &Error{
			Status:  http.StatusBadGateway,
			Code:    "room_offline",
			Message: livePlatformLabel(p) + "直播间当前未开播",
			Action:  ActionRetry,
		}
	}

	headers := map[string]string{}
	for k, v := range plan.Headers {
		headers[k] = v
	}
	for k, v := range activeLine.Headers {
		headers[k] = v
	}
	if headers["Referer"] == "" && plan.Referer != "" {
		headers["Referer"] = plan.Referer
	}

	opts := media.StreamOptions{Headers: headers, Client: cmp.Or(plan.MediaClient, newLiveStreamClient(m, p))}
	var proxiedURL string
	if p == live.PlatformBili && lineID == "" && len(plan.Lines) > 1 {
		urls := make([]string, len(plan.Lines))
		for i, line := range plan.Lines {
			urls[i] = line.URL
		}
		var picked int
		proxiedURL, picked, err = openBiliLiveStream(ctx, scope, urls, opts)
		if err == nil && picked != 0 {
			plan.Lines[0].Active = false
			plan.Lines[picked].Active = true
		}
		if err == nil {
			streamURL = urls[picked]
		}
	} else {
		proxiedURL, err = scope.Stream(ctx, streamURL, opts, false)
	}
	if err != nil {
		if pandaSession != nil {
			return PlaySession{}, ErrUpstream(errors.New("PandaLive 视频流连接失败，请刷新重试"))
		}
		return PlaySession{}, ErrUpstream(err)
	}
	if pandaSession != nil {
		if pandaSession.Err() != nil {
			return PlaySession{}, ErrNeedLogin("PandaLive 登录状态已变更，请重新打开直播间")
		}
		stop := context.AfterFunc(pandaSession, scope.release)
		scope.onRelease(func() { stop() })
	}

	qualities := make([]Quality, 0, len(plan.Qualities))
	for _, q := range plan.Qualities {
		qualities = append(qualities, Quality{
			ID:     q.ID,
			Label:  q.Label,
			Active: q.Active,
		})
	}

	routes := make([]RouteRef, 0, len(plan.Lines)+1)
	for _, l := range plan.Lines {
		routes = append(routes, RouteRef{
			ID:     l.ID,
			Name:   firstNonEmptyString(l.Label, l.ID),
			Active: l.Active && !(useH264Fallback && hasDistinctH264Fallback),
		})
	}
	if hasDistinctH264Fallback {
		fbName := "H.264 兼容线路"
		if activeLine.Label != "" {
			fbName = activeLine.Label + " (H.264 兼容)"
		}
		routes = append(routes, RouteRef{
			ID:     h264FallbackRouteID(activeLine.ID),
			Name:   fbName,
			Active: useH264Fallback,
		})
	}
	if len(routes) == 0 {
		routes = []RouteRef{{ID: "default", Name: livePlatformLabel(p) + "主线", Active: true}}
	}

	followed, ch := m.findFollowed(p, rid)
	canonicalID := encodeLiveRoomID(p, rid)
	author := firstNonEmptyString(plan.Anchor, func() string {
		if ch != nil {
			return ch.Name
		}
		return ""
	}(), livePlatformLabel(p)+" "+rid)
	title := firstNonEmptyString(plan.Title, author)
	sub := firstNonEmptyString(plan.Category, livePlatformLabel(p)+"直播")

	rawCoverURL := ""
	if rawC, ok := req.Extra["rawCover"].(string); ok {
		rawCoverURL = normalizeLiveCoverURL(rawC)
	}
	if p == live.PlatformPandaLive {
		rawCoverURL = firstNonEmptyString(plan.Cover, plan.Avatar)
		if plan.IsAdult {
			sub = "19+ · " + sub
		}
	}
	if m.e.hub != nil {
		m.e.hub.Record(hub.Item{
			Source:    hubSource(ModeLive),
			ID:        canonicalID,
			Title:     title,
			Author:    author,
			Cover:     rawCoverURL,
			Live:      true,
			WatchedAt: time.Now(),
		})
	}

	streamType := adaptStreamType(proxiedURL)
	danmaku := DanmakuInfo{Mode: "none"}
	if live.SupportsDanmaku(p) {
		danmaku = DanmakuInfo{
			Supported:  true,
			Mode:       "live",
			WSEndpoint: "/api/v1/danmaku/ws?" + url.Values{"source": {string(ModeLive)}, "roomId": {canonicalID}}.Encode(),
		}
		if scope.pandaChat.Matches(rid) {
			danmaku.WSEndpoint += "&playSession=" + url.QueryEscape(scope.id)
		}
	}
	return PlaySession{
		ID:          canonicalID,
		Title:       title,
		Subtitle:    sub,
		Author:      author,
		AuthorID:    plan.AnchorID,
		PandaReplay: plan.PandaReplay,
		Cover:       m.e.ImageURL(ModeLive, rawCoverURL),
		IsLive:      true,
		AspectRatio: 16.0 / 9.0,
		StreamURL:   proxiedURL,
		StreamType:  streamType,
		WebURL:      live.CanonicalURL(p, rid),

		AuthorAvatar:   m.e.ImageURL(ModeLive, normalizeLiveCoverURL(plan.Avatar)),
		StreamHost:     streamHost(streamURL),
		StreamProtocol: liveProtocol(streamURL),
		Qualities:      qualities,
		Routes:         routes,
		Episodes:       []Episode{},
		Subtitles:      []Subtitle{},
		Danmaku:        danmaku,
		Actions: PlayActions{
			CanFollow: true,
			Followed:  followed,
		},
	}, nil
}

// The wire model has one compact badge. Prefer a badge with artwork, and
// keep its own caption rather than pairing it with a different medal.
func (it *DanmakuItem) setChatAuthor(author *live.ChatAuthor) {
	if author == nil {
		return
	}
	it.Avatar = author.Avatar
	for _, b := range author.Badges {
		if it.Badge == "" || b.Icon != "" {
			it.Badge, it.BadgeIcon = b.Label, b.Icon
		}
		if b.Icon != "" {
			break
		}
	}
}

// streamHost is the CDN node a stream comes from.
func streamHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// liveProtocol is flv or hls, as a live stream's address tells, "" for neither.
func liveProtocol(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	switch path := strings.ToLower(u.Path); {
	case strings.HasSuffix(path, ".flv"):
		return "flv"
	case strings.HasSuffix(path, ".m3u8"):
		return "hls"
	}
	return ""
}

func (m *liveMode) LiveDanmaku(ctx context.Context, roomID string, connected func(), send func(DanmakuItem)) error {
	p, rid, err := parseLiveRoomID(roomID)
	if err != nil {
		return err
	}
	if !live.SupportsDanmaku(p) {
		return ErrUnsupported(livePlatformLabel(p) + " 暂不支持直播弹幕")
	}
	if p == live.PlatformPandaLive {
		_ = m.restorePandaLive(ctx)
	}
	connected()
	err = m.hub.ConnectDanmaku(ctx, p, rid, func(msg live.DanmakuMsg) {
		if msg.SuperChatBackfill || msg.SuperChatDelete {
			return
		}
		text := strings.TrimSpace(msg.Text)
		if text == "" {
			return
		}
		color := ""
		if msg.Color != 0 {
			color = fmt.Sprintf("#%06X", msg.Color&0xFFFFFF)
		}
		item := DanmakuItem{
			Text:  text,
			User:  msg.User,
			Color: color,
			Mode:  int(msg.Mode),
			Size:  25,
		}
		item.setChatAuthor(msg.Author)
		if p == live.PlatformPandaLive {
			item.ID = msg.ID
		}
		send(item)
	})
	if ctx.Err() != nil && errors.Is(err, context.Canceled) {
		return nil
	}
	if err != nil && p == live.PlatformPandaLive {
		return errors.New("PandaLive 弹幕连接已断开")
	}
	return err
}

func (m *liveMode) Image(ctx context.Context, rawURL string) ([]byte, string, bool, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, "", false, nil
	}
	host := strings.ToLower(u.Hostname())
	var ref string
	client := m.domesticClient
	switch {
	case live.OverseasImageHost(host):
		ref, client = "https://www.twitch.tv/", m.apiClient
	case strings.Contains(host, "hdslb.com") || strings.Contains(host, "bilibili.com"):
		ref = "https://www.bilibili.com/"
	case strings.Contains(host, "huyaimg.com") || strings.Contains(host, "msstatic.com") || strings.Contains(host, "huya.com"):
		ref = "https://www.huya.com/"
	case strings.Contains(host, "douyucdn.cn") || strings.Contains(host, "douyu.com"):
		ref = "https://www.douyu.com/"
	case strings.Contains(host, "douyinpic.com") || strings.Contains(host, "byteimg.com") || strings.Contains(host, "douyin.com"):
		ref = "https://live.douyin.com/"
	case host == "cdn.pandalive.co.kr":
		ref, client = "https://www.pandalive.co.kr/", m.apiClient
	default:
		return nil, "", false, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", false, nil
	}
	req.Header.Set("User-Agent", live.DesktopUA)
	req.Header.Set("Referer", ref)
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", true, ErrUpstream(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", true, &Error{Status: http.StatusBadGateway, Code: "upstream", Message: "图片加载失败：" + resp.Status, Action: ActionRetry}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxImageBytes))
	if err != nil {
		return nil, "", true, ErrUpstream(err)
	}
	return data, resp.Header.Get("Content-Type"), true, nil
}

var liveCookiePlatforms = []live.Platform{live.PlatformHuya, live.PlatformDouyu, live.PlatformTwitch, live.PlatformSOOP}

func (m *liveMode) Auth(context.Context) AuthState {
	var parts []string
	for _, p := range liveCookiePlatforms {
		if liveCredential(m.e.profileDir, p) != "" {
			parts = append(parts, livePlatformLabel(p))
		}
	}
	return AuthState{
		SignedIn:  len(parts) > 0,
		Account:   strings.Join(parts, " / "),
		CanQR:     false,
		CanImport: true,
	}
}

func (m *liveMode) ImportAuth(_ context.Context, raw []byte) (AuthState, error) {
	platform, header, normalized, err := parseLiveAuthImport(raw)
	if err != nil {
		return AuthState{}, err
	}
	if header == "" {
		return AuthState{}, errBadRequest("未解析到有效的直播登录 Cookie")
	}
	fileName := string(platform) + "-cookies.json"
	if err := writeFileAtomic(filepath.Join(m.e.profileDir, fileName), normalized); err != nil {
		return AuthState{}, err
	}
	return m.Auth(context.Background()), nil
}

func (m *liveMode) Logout(context.Context) error {
	for _, p := range liveCookiePlatforms {
		_ = os.Remove(filepath.Join(m.e.profileDir, string(p)+"-cookies.json"))
	}
	return nil
}

func hasLiveCookieFiles(profileDir string) bool {
	return slices.ContainsFunc(liveCookiePlatforms, func(p live.Platform) bool {
		return liveCredential(profileDir, p) != ""
	})
}

func liveCredential(dir string, p live.Platform) string {
	if dir == "" {
		return ""
	}
	data, err := securestore.ReadFile(filepath.Join(dir, string(p)+"-cookies.json"))
	if err != nil {
		return ""
	}
	_, hdr, list, err := parseLiveCookiePayload(data)
	if err != nil {
		return ""
	}
	if live.Overseas(p) {
		_, hdr = livehub.OverseasLogin(p, list)
	}
	return hdr
}

func liveCookieFileModTime(path string) time.Time {
	if path == "" {
		return time.Time{}
	}
	st, err := os.Stat(path)
	if err != nil {
		return time.Time{}
	}
	return st.ModTime()
}

var liveCookieFileMu sync.Mutex

func mergeLiveCookieFile(path string, incoming []*http.Cookie, defaultDomain string) {
	if path == "" || len(incoming) == 0 {
		return
	}
	liveCookieFileMu.Lock()
	defer liveCookieFileMu.Unlock()

	raw, err := securestore.ReadFile(path)
	if err != nil {
		return
	}
	var list []dy.Cookie
	if json.Unmarshal(bytes.TrimSpace(raw), &list) != nil || len(list) == 0 {
		_, hdr, _, perr := parseLiveCookiePayload(raw)
		if perr != nil || hdr == "" {
			return
		}
		for part := range strings.SplitSeq(hdr, ";") {
			k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
			k, v = strings.TrimSpace(k), strings.Trim(strings.TrimSpace(v), `"`)
			if ok && k != "" && v != "" {
				list = append(list, dy.Cookie{Name: k, Value: v, Domain: defaultDomain, Path: "/"})
			}
		}
	}
	merged, changed := livehub.MergeDYCookies(list, incoming, defaultDomain, time.Now())
	if !changed {
		return
	}
	if data, err := json.MarshalIndent(merged, "", "  "); err == nil {
		_ = writeFileAtomic(path, data)
	}
}

func parseLiveAuthImport(raw []byte) (live.Platform, string, []byte, error) {
	var env struct {
		Platform string          `json:"platform"`
		Cookie   string          `json:"cookie"`
		Cookies  json.RawMessage `json:"cookies"`
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "", "", nil, errBadRequest("Cookie 内容为空")
	}
	var explicit live.Platform
	payload := trimmed
	if trimmed[0] == '{' && json.Unmarshal(trimmed, &env) == nil && (env.Platform != "" || env.Cookie != "" || len(env.Cookies) > 0) {
		switch strings.ToLower(strings.TrimSpace(env.Platform)) {
		case "huya", "hy", "虎牙":
			explicit = live.PlatformHuya
		case "douyu", "dy", "斗鱼":
			explicit = live.PlatformDouyu
		case "twitch":
			explicit = live.PlatformTwitch
		case "soop":
			explicit = live.PlatformSOOP
		case string(live.PlatformPandaLive), "pandatv":
			return "", "", nil, errBadRequest("请使用 PandaLive 独立授权入口")
		}
		switch {
		case len(env.Cookies) > 0:
			payload = env.Cookies
		case env.Cookie != "":
			b, _ := json.Marshal(env.Cookie)
			payload = b
		}
	}
	inferred, hdr, cs, err := parseLiveCookiePayload(payload)
	if err != nil {
		return "", "", nil, errBadRequest("Cookie 格式不对：" + err.Error())
	}
	p := explicit
	if p == "" {
		p = inferred
	}
	if !slices.Contains(liveCookiePlatforms, p) {
		return "", "", nil, errBadRequest("请导入虎牙、斗鱼、Twitch 或 SOOP 登录 Cookie")
	}
	if live.Overseas(p) {
		cs, hdr = livehub.OverseasLogin(p, cs)
	}
	norm, err := json.Marshal(cs)
	if err != nil {
		return "", "", nil, err
	}
	return p, hdr, norm, nil
}

func parseLiveCookiePayload(raw []byte) (live.Platform, string, []dy.Cookie, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "", "", nil, errors.New("empty cookies")
	}
	var cs []dy.Cookie
	switch trimmed[0] {
	case '[':
		if err := json.Unmarshal(trimmed, &cs); err != nil {
			return "", "", nil, err
		}
	case '{':
		var obj struct {
			Cookie  string      `json:"cookie"`
			Cookies []dy.Cookie `json:"cookies"`
		}
		if err := json.Unmarshal(trimmed, &obj); err != nil {
			return "", "", nil, err
		}
		if len(obj.Cookies) > 0 {
			cs = obj.Cookies
		} else if strings.TrimSpace(obj.Cookie) != "" {
			cs = parsePlainCookieText(obj.Cookie)
		}
	case '"':
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return "", "", nil, err
		}
		cs = parsePlainCookieText(s)
	default:
		cs = parsePlainCookieText(string(trimmed))
	}
	if len(cs) == 0 {
		return "", "", nil, errors.New("未找到有效 Cookie 键值对")
	}

	var pairs []string
	var platform live.Platform
	clean := make([]dy.Cookie, 0, len(cs))
	for _, c := range cs {
		name := strings.TrimSpace(c.Name)
		val := strings.TrimSpace(c.Value)
		if name == "" || val == "" {
			continue
		}
		dom := strings.ToLower(strings.TrimSpace(c.Domain))
		if dom == "pandalive.co.kr" || strings.HasSuffix(dom, ".pandalive.co.kr") {
			continue // Ignore PandaLive entries in mixed browser cookie exports.
		}
		clean = append(clean, c)
		pairs = append(pairs, name+"="+val)
		lname := strings.ToLower(name)
		switch {
		case platform == "" && name == "auth-token":
			platform = live.PlatformTwitch
		case platform == "" && name == "AuthTicket":
			platform = live.PlatformSOOP
		case strings.Contains(dom, "huya.com"), lname == "yyuid", lname == "udb_biztoken", lname == "udb_passdata":
			if platform == "" {
				platform = live.PlatformHuya
			}
		case strings.Contains(dom, "douyu.com"), strings.HasPrefix(lname, "acf_"), lname == "dy_did":
			if platform == "" {
				platform = live.PlatformDouyu
			}
		}
	}
	return platform, strings.Join(pairs, "; "), clean, nil
}

// parsePlainCookieText parses Cookie header strings ("k1=v1; k2=v2" or
// "Cookie: ..."), Netscape cookies.txt tab-separated lines, or newline-delimited
// key=value pairs for MyLive.
func parsePlainCookieText(raw string) []dy.Cookie {
	var out []dy.Cookie
	seen := map[string]int{}
	add := func(c dy.Cookie) {
		c.Name = strings.TrimSpace(c.Name)
		c.Value = strings.TrimSpace(c.Value)
		if c.Name == "" || c.Value == "" {
			return
		}
		if c.Path == "" {
			c.Path = "/"
		}
		if idx, ok := seen[c.Name]; ok {
			out[idx] = c
			return
		}
		seen[c.Name] = len(out)
		out = append(out, c)
	}
	for line := range strings.SplitSeq(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "# ") || line == "#" {
			continue
		}
		if strings.HasPrefix(line, "#HttpOnly_") {
			line = strings.TrimPrefix(line, "#HttpOnly_")
		}
		if cols := strings.Split(line, "\t"); len(cols) >= 7 {
			add(dy.Cookie{Domain: cols[0], Path: cols[2], Name: cols[5], Value: cols[6]})
			continue
		}
		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "cookie:") {
			line = strings.TrimSpace(line[len("cookie:"):])
		}
		for part := range strings.SplitSeq(line, ";") {
			k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
			if !ok {
				continue
			}
			add(dy.Cookie{Name: k, Value: strings.Trim(strings.TrimSpace(v), `"`)})
		}
	}
	return out
}
