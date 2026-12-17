package app

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"douyin/internal/hub"
	"douyin/internal/yt"
)

type ytRootKind uint8

const (
	ytRootHome ytRootKind = iota
	ytRootExplore
	ytRootSubs
	ytRootLive
	ytRootMine
)

func (r ytRootKind) title() string {
	switch r {
	case ytRootExplore:
		return "探索"
	case ytRootSubs:
		return "订阅"
	case ytRootLive:
		return "直播"
	case ytRootMine:
		return "我的"
	default:
		return "首页"
	}
}

type ytPageKind uint8

const (
	ytPageSearch ytPageKind = iota
	ytPagePlayer
	ytPageChannel
)

const (
	ytRequestTimeout = 25 * time.Second
	ytSuggestDelay   = 300 * time.Millisecond
)

type ytVideoList struct {
	items   []yt.Video
	seen    map[string]bool
	cont    string
	hasMore bool
	loaded  bool
	loading bool
	err     string
	list    ui.ListState
	gen     int
}

func newYTVideoList() *ytVideoList {
	return &ytVideoList{seen: map[string]bool{}, hasMore: true}
}

func (l *ytVideoList) reset() {
	l.gen++
	l.items = nil
	l.seen = map[string]bool{}
	l.cont = ""
	l.hasMore = true
	l.loaded = false
	l.loading = false
	l.err = ""
	l.list = ui.ListState{}
}

func (l *ytVideoList) appendUnique(items []yt.Video) int {
	if l.seen == nil {
		l.seen = map[string]bool{}
	}
	added := 0
	for _, v := range items {
		if v.ID != "" {
			if l.seen[v.CardKey()] {
				continue
			}
			l.seen[v.CardKey()] = true
		}
		l.items = append(l.items, v)
		added++
	}
	return added
}

type ytChannelState struct {
	info    yt.ChannelInfo
	videos  *ytVideoList
	loaded  bool
	loading bool
	err     string
	gen     int
	subBusy bool
}

type ytPage struct {
	kind    ytPageKind
	title   string
	query   string
	results *ytVideoList
	video   yt.Video
	channel *ytChannelState
}

type ytApp struct {
	svc yt.Service
	cfg yt.Config
	img *images

	root  ytRootKind
	stack []*ytPage

	home        *ytVideoList
	exploreIdx  int
	exploreList map[int]*ytVideoList
	subs        *ytVideoList
	live        *ytVideoList
	mineTab     int // 0=历史 1=稍后观看 2=赞过
	mineLists   map[int]*ytVideoList

	searchBox     ui.Handle
	searchFieldEl ui.Element
	sugs          []string
	sugFor        string
	suggestDelay  time.Duration

	player   *ytPlayer
	prefetch ytWatchPrefetch

	downloads           []*ytDownloadJob
	downloadsOpen       bool
	downloadOptions     *ytDownloadOptions
	downloadOptionsOpen bool

	authChecked       bool
	signedIn          bool
	account           yt.Account
	loginOpen         bool
	accountOpen       bool
	authLoading       bool
	authDeviceCode    string
	authUserCode      string
	authActivateURL   string
	authQRBmp         *ui.Bitmap
	authStatus        yt.DeviceAuthStatus
	authMsg           string
	authErr           string
	authGen           int
	authCancel        context.CancelFunc
	verify            *mygo.WebView // Google's sign-in, while YouTube wants one (ytOpenVerify)
	webAuth           ytWebAuth
	authPollInterval  time.Duration
	authBrowserOpened bool
	logoutBusy        bool
}

func newYTApp(cfg yt.Config) *ytApp {
	return &ytApp{
		cfg:          cfg,
		root:         ytRootHome,
		home:         newYTVideoList(),
		exploreList:  map[int]*ytVideoList{},
		subs:         newYTVideoList(),
		live:         newYTVideoList(),
		mineLists:    map[int]*ytVideoList{},
		suggestDelay: ytSuggestDelay,
	}
}

func (y *ytApp) initImages(a *app) {
	if y == nil || y.svc == nil {
		return
	}
	svc := y.svc
	im := newImages(func(u string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return svc.Image(ctx, u)
	}, a.post)
	if a.cacheDir != "" {
		im.cacheDir = filepath.Join(a.cacheDir, "yt-covers")
	}
	im.releasePixels = a.win != nil
	y.img = im
}

func (y *ytApp) top() *ytPage {
	if y == nil || len(y.stack) == 0 {
		return nil
	}
	return y.stack[len(y.stack)-1]
}

func (y *ytApp) exploreFeed(idx int) *ytVideoList {
	if idx < 0 || idx >= len(yt.ExploreChannels) {
		idx = 0
	}
	l := y.exploreList[idx]
	if l == nil {
		l = newYTVideoList()
		y.exploreList[idx] = l
	}
	return l
}

func (y *ytApp) mineFeed(tab int) *ytVideoList {
	l := y.mineLists[tab]
	if l == nil {
		l = newYTVideoList()
		y.mineLists[tab] = l
	}
	return l
}

func ytFirstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func (a *app) ytModalOpen() bool {
	if a.mode != modeYouTube || a.yt == nil {
		return false
	}
	return a.yt.loginOpen || a.yt.accountOpen || a.yt.verify != nil
}

func (a *app) ytSelectRoot(root ytRootKind) {
	y := a.ensureYT()
	if y == nil {
		return
	}
	a.ytStopPlayer()
	if a.theater || a.fullScreen() { // the root page plays nothing to fill the window with
		a.setFullScreen(false)
	}
	y.stack = nil
	y.root = root
	a.ytEnsureActiveLoaded()
}

func (a *app) ytPop() {
	y := a.yt
	if y == nil || len(y.stack) == 0 {
		return
	}
	top := y.top()
	if top != nil && top.kind == ytPagePlayer {
		a.ytStopPlayer()
	}
	y.stack = y.stack[:len(y.stack)-1]
}

func (a *app) ytPageRefresh() (string, bool, func()) {
	y := a.yt
	if y == nil || y.svc == nil {
		return "", false, nil
	}
	if p := y.top(); p != nil {
		switch p.kind {
		case ytPageSearch:
			if p.results != nil {
				return "刷新", p.results.loading, func() { a.ytLoadSearch(p, true) }
			}
		case ytPageChannel:
			if st := p.channel; st != nil && st.videos != nil {
				return "刷新", st.loading || st.videos.loading, func() { a.ytLoadChannel(st, true) }
			}
		}
		return "", false, nil
	}
	switch y.root {
	case ytRootHome:
		return "刷新", y.home.loading, func() { a.ytLoadHome(true) }
	case ytRootExplore:
		idx := y.exploreIdx
		return "刷新", y.exploreFeed(idx).loading, func() { a.ytLoadExplore(idx, true) }
	case ytRootSubs:
		if y.signedIn {
			return "刷新", y.subs.loading, func() { a.ytLoadSubs(true) }
		}
	case ytRootLive:
		return "刷新", y.live.loading, func() { a.ytLoadLive(true) }
	case ytRootMine:
		if y.signedIn {
			tab := y.mineTab
			return "刷新", y.mineFeed(tab).loading, func() { a.ytLoadMine(tab, true) }
		}
	}
	return "", false, nil
}

func (a *app) ytEnsureActiveLoaded() {
	y := a.yt
	if y == nil || y.svc == nil {
		return
	}
	if !y.authChecked {
		y.authChecked = true
		a.ytCheckSavedWebSession(y)
		if _, remote := y.svc.(*serverYT); remote {
			a.ytRefreshAccount()
		} else if y.svc.HasSession() {
			y.signedIn = true
			y.account = y.svc.CurrentAccount()
			a.ytRefreshAccount()
		}
	}
	if top := y.top(); top != nil {
		if top.kind == ytPagePlayer && y.player != nil && y.player.pl.vp == nil && !y.player.loading && y.player.errMsg == "" {
			a.ytLoadWatchAndPlay(y.player, y.player.resume)
		}
		return
	}
	switch y.root {
	case ytRootHome:
		if !y.home.loaded && !y.home.loading && y.home.err == "" {
			a.ytLoadHome(true)
		}
	case ytRootExplore:
		l := y.exploreFeed(y.exploreIdx)
		if !l.loaded && !l.loading && l.err == "" {
			a.ytLoadExplore(y.exploreIdx, true)
		}
	case ytRootSubs:
		if !y.subs.loaded && !y.subs.loading && y.subs.err == "" {
			a.ytLoadSubs(true)
		}
	case ytRootLive:
		if !y.live.loaded && !y.live.loading && y.live.err == "" {
			a.ytLoadLive(true)
		}
	case ytRootMine:
		l := y.mineFeed(y.mineTab)
		if !l.loaded && !l.loading && l.err == "" {
			a.ytLoadMine(y.mineTab, true)
		}
	}
}

func (a *app) ytLoadFeed(l *ytVideoList, reset bool, fetchFn func(ctx context.Context, cont string) (yt.FeedPage, error)) {
	y := a.yt
	if y == nil || l == nil || y.svc == nil {
		return
	}
	if reset {
		l.reset()
	} else if l.loading || !l.hasMore {
		return
	}
	l.loading = true
	l.err = ""
	gen := l.gen
	cont := l.cont
	svc := y.svc

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), ytRequestTimeout)
		page, err := fetchFn(ctx, cont)
		cancel()
		a.post(func() {
			if a.yt != y || l.gen != gen {
				return
			}
			l.loading = false
			l.loaded = true
			if err != nil {
				if errors.Is(err, yt.ErrNeedLogin) {
					l.err = "请先点击右上角「登录」授权 YouTube 账号"
				} else {
					l.err = err.Error()
				}
				return
			}
			added := l.appendUnique(page.Items)
			l.cont = page.Continuation
			l.hasMore = page.HasMore && page.Continuation != "" && added > 0
		})
		if err != nil {
			return
		}
		// The page shows first: the avatars come after, when the feed lacks them.
		owned := slices.Clone(page.Items)
		svc.FillOwners(context.Background(), owned)
		a.post(func() {
			if a.yt != y || l.gen != gen {
				return
			}
			byID := make(map[string]yt.Video, len(owned))
			for _, v := range owned {
				byID[v.CardKey()] = v
			}
			for i := range l.items {
				if v, ok := byID[l.items[i].CardKey()]; ok && l.items[i].AuthorAvatar == "" {
					l.items[i].AuthorAvatar = v.AuthorAvatar
					l.items[i].ChannelID = ytFirstNonEmpty(l.items[i].ChannelID, v.ChannelID)
				}
			}
		})
	}()
}

func (a *app) ytLoadHome(reset bool) {
	y := a.yt
	if y == nil || y.svc == nil {
		return
	}
	svc := y.svc
	a.ytLoadFeed(y.home, reset, svc.Home)
}

func (a *app) ytLoadExplore(idx int, reset bool) {
	y := a.yt
	if y == nil || y.svc == nil {
		return
	}
	if idx < 0 || idx >= len(yt.ExploreChannels) {
		idx = 0
	}
	y.exploreIdx = idx
	ch := yt.ExploreChannels[idx]
	svc := y.svc
	a.ytLoadFeed(y.exploreFeed(idx), reset, func(ctx context.Context, cont string) (yt.FeedPage, error) {
		return svc.TopicFeed(ctx, ch.ID, cont)
	})
}

func (a *app) ytLoadSubs(reset bool) {
	y := a.yt
	if y == nil || y.svc == nil {
		return
	}
	svc := y.svc
	a.ytLoadFeed(y.subs, reset, svc.Subscriptions)
}

func (a *app) ytLoadLive(reset bool) {
	y := a.yt
	if y == nil || y.svc == nil {
		return
	}
	svc := y.svc
	a.ytLoadFeed(y.live, reset, func(ctx context.Context, cont string) (yt.FeedPage, error) {
		return svc.TopicFeed(ctx, yt.LiveChannelID, cont)
	})
}

func (a *app) ytLoadMine(tab int, reset bool) {
	y := a.yt
	if y == nil || y.svc == nil {
		return
	}
	y.mineTab = tab
	bid := yt.BrowseHistory
	switch tab {
	case 1:
		bid = yt.BrowseWatchLater
	case 2:
		bid = yt.BrowseLiked
	}
	svc := y.svc
	a.ytLoadFeed(y.mineFeed(tab), reset, func(ctx context.Context, cont string) (yt.FeedPage, error) {
		return svc.LibraryFeed(ctx, bid, cont)
	})
}

func (a *app) ytSearch(raw string) {
	y := a.ensureYT()
	if y == nil || y.svc == nil {
		return
	}
	q := strings.TrimSpace(raw)
	if q == "" {
		return
	}
	a.cancelSuggestions()
	y.sugs, y.sugFor = nil, ""
	// Direct video ID or YouTube watch/youtu.be/shorts URL opens the player directly.
	if vid := yt.ExtractVideoID(q); vid != "" {
		a.ytOpenVideo(yt.Video{ID: vid, Title: vid})
		return
	}
	if a.hub != nil {
		a.hub.RecordSearch(q, hub.YouTube)
	}
	a.ytStopPlayer()
	p := &ytPage{
		kind:    ytPageSearch,
		title:   "搜索：" + q,
		query:   q,
		results: newYTVideoList(),
	}
	if top := y.top(); top != nil && top.kind == ytPageSearch {
		y.stack[len(y.stack)-1] = p
	} else {
		y.stack = append(y.stack, p)
	}
	a.ytLoadSearch(p, true)
}

// Refresh the submitted query in place, without recording another history
// item or treating any text currently in the search field as a new request.
func (a *app) ytLoadSearch(p *ytPage, reset bool) {
	if a.yt == nil || a.yt.svc == nil || p == nil || p.results == nil {
		return
	}
	q, svc := p.query, a.yt.svc
	a.ytLoadFeed(p.results, reset, func(ctx context.Context, cont string) (yt.FeedPage, error) {
		return svc.Search(ctx, q, cont)
	})
}

func (a *app) ytSuggest() {
	y := a.yt
	if y == nil || y.svc == nil {
		return
	}
	a.scheduleSuggestions(y.suggestDelay, 6*time.Second, y.svc.Suggest, func(q string, words []string) {
		if a.yt == y {
			y.sugs, y.sugFor = words, q
		}
	})
}

func (a *app) ytOpenChannel(channelID, name, avatar string) {
	if strings.TrimSpace(channelID) == "" {
		return
	}
	y := a.ensureYT()
	if y == nil || y.svc == nil {
		return
	}
	a.ytStopPlayer()
	st := &ytChannelState{
		info: yt.ChannelInfo{
			ID:     channelID,
			Name:   name,
			Avatar: avatar,
		},
		videos: newYTVideoList(),
	}
	p := &ytPage{
		kind:    ytPageChannel,
		title:   ytFirstNonEmpty(name, "频道主页"),
		channel: st,
	}
	y.stack = append(y.stack, p)
	a.ytLoadChannel(st, true)
}

func (a *app) ytLoadChannel(st *ytChannelState, reset bool) {
	y := a.yt
	if y == nil || y.svc == nil || st == nil {
		return
	}
	if reset {
		st.gen++
		st.videos.reset()
		st.loading = true
		st.err = ""
	} else if st.videos.loading || !st.videos.hasMore {
		return
	} else {
		st.videos.loading = true
	}
	gen := st.gen
	cont := st.videos.cont
	cid := st.info.ID
	svc := y.svc

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), ytRequestTimeout)
		info, err := svc.Channel(ctx, cid, cont)
		cancel()
		a.post(func() {
			if a.yt != y || st.gen != gen {
				return
			}
			st.loading = false
			st.loaded = true
			st.videos.loading = false
			st.videos.loaded = true
			if err != nil {
				st.err = err.Error()
				st.videos.err = err.Error()
				return
			}
			if reset {
				st.info.Subscribed = info.Subscribed
				if info.Name != "" {
					st.info.Name = info.Name
				}
				if info.Handle != "" {
					st.info.Handle = info.Handle
				}
				if info.Avatar != "" {
					st.info.Avatar = info.Avatar
				}
				if info.Banner != "" {
					st.info.Banner = info.Banner
				}
				if info.SubCountText != "" {
					st.info.SubCountText = info.SubCountText
				}
				if info.Description != "" {
					st.info.Description = info.Description
				}
			}
			added := st.videos.appendUnique(info.Videos)
			st.videos.cont = info.Continuation
			st.videos.hasMore = info.Continuation != "" && added > 0
		})
	}()
}

func (a *app) ytRefreshAccount() {
	y := a.yt
	if y == nil || y.svc == nil {
		return
	}
	svc, gen := y.svc, y.authGen
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		acc, err := svc.Account(ctx)
		cancel()
		a.post(func() {
			if a.yt != y || y.authGen != gen || y.logoutBusy {
				return
			}
			if _, remote := svc.(*serverYT); remote {
				if err == nil {
					y.signedIn, y.account = true, acc
				}
				return
			}
			if err != nil {
				if errors.Is(err, yt.ErrNeedLogin) && !svc.HasSession() {
					if y.webPlaybackEnabled() {
						a.ytApplySyncAccount(y, false, yt.Account{})
					} else {
						a.ytTVIdentityChanged(y, false, yt.Account{})
					}
				}
				return
			}
			if y.account.ChannelVerified && acc.ChannelVerified && y.account.ChannelID != acc.ChannelID {
				a.ytTVIdentityChanged(y, true, acc)
				return
			}
			y.signedIn = true
			y.account = acc
		})
	}()
}

func (a *app) ytLogout() {
	y := a.yt
	if y == nil || y.svc == nil || y.logoutBusy {
		return
	}
	y.logoutBusy = true
	a.ytCloseLogin()
	y.prefetch.close()
	svc := y.svc
	go func() {
		var err error
		if syncOnly, ok := svc.(interface{ LogoutSync() error }); ok {
			err = syncOnly.LogoutSync()
		} else {
			err = svc.Logout()
		}
		a.post(func() {
			if a.yt != y {
				return
			}
			y.logoutBusy = false
			if err != nil && svc.HasSession() && y.account == svc.CurrentAccount() {
				a.toast = "退出账号同步失败，请重试"
				return
			}
			if svc.HasSession() {
				a.ytTVIdentityChanged(y, true, svc.CurrentAccount())
			} else {
				if !y.webPlaybackEnabled() {
					y.setWebIdentity(yt.PlaybackGuest, false)
				}
				a.ytApplySyncAccount(y, false, yt.Account{})
			}
			y.accountOpen = y.signedIn || y.webPlaybackEnabled()
			switch {
			case err != nil:
				a.toast = "YouTube 退出登录未完成，请核对账号后重试"
			case y.signedIn:
				a.toast = "同步账号已切换，请重新确认网页播放账号"
			case y.webPlaybackEnabled():
				a.toast = "已退出账号同步，网页播放保持启用"
			default:
				a.toast = "已退出账号同步"
			}
			a.ytLoadHome(true)
		})
	}()
}

func (a *app) ytToggleChannelSubscribe(st *ytChannelState) {
	y := a.yt
	if y == nil || y.svc == nil || st == nil || st.subBusy || st.info.ID == "" {
		return
	}
	if !y.signedIn {
		a.ytOpenSyncLogin()
		return
	}
	want := !st.info.Subscribed
	st.subBusy = true
	cid := st.info.ID
	svc := y.svc
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		err := svc.SetSubscribed(ctx, cid, want)
		cancel()
		a.post(func() {
			if a.yt != y {
				return
			}
			st.subBusy = false
			if err != nil {
				a.toast = "订阅操作失败：" + err.Error()
				return
			}
			st.info.Subscribed = want
			a.toast = onOff(want, "已订阅频道", "已取消订阅")
		})
	}()
}
