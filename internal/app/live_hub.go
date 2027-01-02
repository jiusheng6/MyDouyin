package app

import (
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
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	mygonetproxy "github.com/egoist/mygo/netproxy"
	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
	"douyin/internal/dy"
	"douyin/internal/hub"
	livepkg "douyin/internal/live"
	"douyin/internal/live/livehub"
	"douyin/internal/live/pandalive"
	"douyin/internal/live/youtube"
	"douyin/internal/netproxy"
	"douyin/internal/securestore"
	"douyin/internal/tiktok"
	"douyin/internal/yt"
)

const (
	liveFollowsFile = "live-follows.json"

	liveAutoGroupValue    = "__auto__"
	liveStatusPollEvery   = 90 * time.Second
	livePauseSuspendAfter = 10 * time.Second
	livePauseRefreshAfter = 60 * time.Second
	liveOccludeGrace      = 8 * time.Second
	liveMaxCellMessages   = 300
)

type liveGridLayout string

const (
	liveLayout1x1    liveGridLayout = "1x1"
	liveLayout1x2    liveGridLayout = "1x2"
	liveLayout2x1    liveGridLayout = "2x1"
	liveLayout1Plus2 liveGridLayout = "1+2"
	liveLayout2x2    liveGridLayout = "2x2"
	liveLayout2x3    liveGridLayout = "2x3"
	liveLayout3x3    liveGridLayout = "3x3"
)

const liveMaxCells = 9

// allLiveLayouts go by how many panes they show.
var allLiveLayouts = []liveGridLayout{
	liveLayout1x1,
	liveLayout1x2,
	liveLayout2x1,
	liveLayout1Plus2,
	liveLayout2x2,
	liveLayout2x3,
	liveLayout3x3,
}

// liveLayoutFor is the smallest grid that shows n rooms.
func liveLayoutFor(n int) liveGridLayout {
	i := slices.IndexFunc(allLiveLayouts, func(ly liveGridLayout) bool { return ly.visibleCount() >= n })
	return allLiveLayouts[i]
}

// cols is how many panes the top row has.
func (ly liveGridLayout) cols() int {
	switch ly {
	case liveLayout1x2, liveLayout1Plus2, liveLayout2x2:
		return 2
	case liveLayout2x3, liveLayout3x3:
		return 3
	default:
		return 1
	}
}

func (ly liveGridLayout) visibleCount() int {
	switch ly {
	case liveLayout1x2, liveLayout2x1:
		return 2
	case liveLayout1Plus2:
		return 3
	case liveLayout2x2:
		return 4
	case liveLayout2x3:
		return 6
	case liveLayout3x3:
		return 9
	default:
		return 1
	}
}

func (ly liveGridLayout) description() string {
	switch ly {
	case liveLayout1x2:
		return "左右双屏 (1x2)"
	case liveLayout2x1:
		return "上下双屏 (2x1)"
	case liveLayout1Plus2:
		return "主副三屏 (1+2)"
	case liveLayout2x2:
		return "四宫格同看 (2x2)"
	case liveLayout2x3:
		return "六宫格同看 (2x3)"
	case liveLayout3x3:
		return "九宫格同看 (3x3)"
	default:
		return "单屏专注 (1x1)"
	}
}

// YouTube shares its sign-in session with the YouTube mode. Kick has none.
var liveAccountPlatforms = []livepkg.Platform{
	livepkg.PlatformHuya,
	livepkg.PlatformDouyu,
	livepkg.PlatformBili,
	livepkg.PlatformDouyin,
	livepkg.PlatformYouTube,
	livepkg.PlatformPandaLive,
	livepkg.PlatformTwitch,
	livepkg.PlatformSOOP,
}

var livePlatforms = []livepkg.Platform{
	livepkg.PlatformHuya,
	livepkg.PlatformDouyu,
	livepkg.PlatformBili,
	livepkg.PlatformDouyin,
	livepkg.PlatformPandaLive,
	livepkg.PlatformTwitch,
	livepkg.PlatformKick,
	livepkg.PlatformSOOP,
}

func liveHasAccount(p livepkg.Platform) bool {
	return slices.Contains(liveAccountPlatforms, p)
}

var liveFilterPlatforms = append(slices.Clone(livePlatforms), livepkg.PlatformYouTube)

func livePlatformLabel(p livepkg.Platform) string {
	switch p {
	case livepkg.PlatformHuya:
		return "虎牙"
	case livepkg.PlatformDouyu:
		return "斗鱼"
	case livepkg.PlatformBili:
		return "B站"
	case livepkg.PlatformDouyin:
		return "抖音"
	case livepkg.PlatformYouTube:
		return "YouTube"
	case livepkg.PlatformPandaLive:
		return "PandaLive"
	case livepkg.PlatformTwitch:
		return "Twitch"
	case livepkg.PlatformKick:
		return "Kick"
	case livepkg.PlatformSOOP:
		return "SOOP"
	default:
		return "网页"
	}
}

var (
	iconLiveEdit  = strokeIcon(`<path d="M12 20h9"/><path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4Z"/>`)
	iconLiveTrash = strokeIcon(`<path d="M3 6h18"/><path d="M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"/><path d="M19 6l-1 14a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2L5 6"/>`)
	iconLiveCheck = strokeIcon(`<path d="m5 12 5 5L20 7"/>`)
)

func livePlatformLogo(p livepkg.Platform) *ui.Bitmap {
	switch p {
	case livepkg.PlatformHuya:
		return platHuyaLogo
	case livepkg.PlatformDouyu:
		return platDouyuLogo
	case livepkg.PlatformBili:
		return platBiliLogo
	case livepkg.PlatformDouyin:
		return platDouyinLogo
	case livepkg.PlatformPandaLive:
		return platPandaLiveLogo
	case livepkg.PlatformTwitch:
		return platTwitchLogo
	case livepkg.PlatformKick:
		return platKickLogo
	case livepkg.PlatformSOOP:
		return platSOOPLogo
	case livepkg.PlatformYouTube:
		return youtubeLogo
	default:
		return liveLogo
	}
}

func livePlatformBadge(c *ui.Context, p livepkg.Platform, size float32) ui.Element {
	r := size * 0.225
	box := ui.Box(c).Size(size, size).Radius(r).Shrink(0)
	box.Children(func() {
		ui.Image(c, livePlatformLogo(p)).Size(size, size).Fit(ui.Contain)
		// Crisp hairline rim so dark-ground icons (Douyin) separate cleanly from dark cards.
		ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Radius(r).
			Border(1, ui.RGBA(255, 255, 255, 0.12)).PassThrough()
	})
	return box
}

// liveChanDrag carries a channel dragged from the left shelf or search results
// onto a spatial drop partition over the video stage.
type liveChanDrag struct {
	Platform livepkg.Platform
	RoomID   string
	VideoID  string
	Name     string
	Title    string
	Cover    string
	ChanID   string
}

type liveChanDragTrack struct {
	on   bool
	cur  liveChanDrag
	seen bool
	next liveChanDrag
}

func (t *liveChanDragTrack) see(v liveChanDrag, over bool) {
	if over {
		t.seen, t.next = true, v
	}
}

func (t *liveChanDragTrack) watch(el ui.Element) {
	t.see(ui.DragOver[liveChanDrag](el))
	ui.Drop[liveChanDrag](el)
}

func (t *liveChanDragTrack) settle() bool {
	changed := t.on != t.seen || t.cur != t.next
	t.on, t.cur, t.seen, t.next = t.seen, t.next, false, liveChanDrag{}
	return changed
}

func livePlatformColor(p livepkg.Platform) ui.Color {
	switch p {
	case livepkg.PlatformHuya:
		return ui.Hex("#ff8800")
	case livepkg.PlatformDouyu:
		return ui.Hex("#ff5d23")
	case livepkg.PlatformBili:
		return biliAccent
	case livepkg.PlatformDouyin:
		return douyinAccent
	case livepkg.PlatformYouTube:
		return youtubeAccent
	case livepkg.PlatformPandaLive:
		return ui.Hex("#00966e")
	case livepkg.PlatformTwitch:
		return ui.Hex("#9146ff")
	case livepkg.PlatformKick:
		return ui.Hex("#53FC18")
	case livepkg.PlatformSOOP:
		return ui.Hex("#1666FF")
	default:
		return liveAccent
	}
}

func liveEncodeHubID(p livepkg.Platform, roomID, videoID string) string {
	pStr := strings.TrimSpace(string(p))
	rStr := strings.TrimSpace(roomID)
	if pStr == "" || rStr == "" {
		return ""
	}
	if p == livepkg.PlatformYouTube && livepkg.IsYouTubeVideoID(videoID) {
		rStr += ":" + videoID
	}
	return pStr + ":" + rStr
}

func liveDecodeHubID(id string) (liveChanDrag, bool) {
	rawP, rawR, ok := strings.Cut(strings.TrimSpace(id), ":")
	room := liveChanDrag{Platform: livepkg.Platform(strings.ToLower(strings.TrimSpace(rawP))), RoomID: strings.TrimSpace(rawR)}
	if room.Platform == livepkg.PlatformYouTube {
		var pinned bool
		room.RoomID, room.VideoID, pinned = strings.Cut(room.RoomID, ":")
		if pinned && !livepkg.IsYouTubeVideoID(room.VideoID) {
			return liveChanDrag{}, false
		}
	}
	return room, ok && livepkg.IsLivePlatform(room.Platform) && room.RoomID != ""
}

// liveService is satisfied directly by *livehub.Hub; tests may wrap or stub it
// for deterministic offline multi-platform stream and danmaku verification.
type liveService interface {
	ResolveInput(ctx context.Context, raw string, fallback livepkg.Platform) (livepkg.ParsedInput, error)
	CheckStatus(ctx context.Context, platform livepkg.Platform, roomID string) (livepkg.RoomStatus, error)
	CheckStatuses(ctx context.Context, channels []livepkg.Channel) map[string]livepkg.RoomStatus
	ResolveStream(ctx context.Context, req livepkg.StreamRequest) (livepkg.StreamPlan, error)
	Search(ctx context.Context, keyword string, platform livepkg.Platform, skip ...livepkg.Platform) ([]livepkg.SearchRoom, error)
	PandaLiveCatalog(ctx context.Context, keyword string, page int) ([]livepkg.SearchRoom, bool, error)
	PandaLiveRooms(ctx context.Context, page int) ([]livepkg.SearchRoom, bool, error)
	PandaLiveFollowing(ctx context.Context, page int) ([]livepkg.SearchRoom, bool, error)
	PandaLiveBookmark(ctx context.Context, id, action string) (bool, error)
	PandaLiveBalance(ctx context.Context, account string) (int64, error)
	PandaLiveProfile(context.Context, string) (pandalive.Profile, error)
	PandaLiveAdultRooms(ctx context.Context, keyword string, page int) ([]livepkg.SearchRoom, bool, error)
	PandaLiveVerified() bool
	SignInPandaLive(ctx context.Context, cookies []*http.Cookie) (string, error)
	PandaLiveAccount() string
	SignOutPandaLive()
	ConnectDanmaku(ctx context.Context, platform livepkg.Platform, roomID string, onMsg func(livepkg.DanmakuMsg)) error
	CanSendDanmaku(platform livepkg.Platform) bool
	SendDanmaku(ctx context.Context, platform livepkg.Platform, roomID, text string) (livepkg.DanmakuMsg, error)
	AccountFollows(ctx context.Context, skip ...livepkg.Platform) []livepkg.AccountFollows
	Hot(ctx context.Context, platform livepkg.Platform, skip ...livepkg.Platform) dy.Pager[livepkg.SearchRoom]
	Areas(ctx context.Context, platform livepkg.Platform) ([]livepkg.Area, error)
	AreaRooms(ctx context.Context, platform livepkg.Platform, area string) dy.Pager[livepkg.SearchRoom]
}

// MyLive tabs share the hub and its account route. Passwords and paid
// access confirmations stay on each individual liveCell.
type pandaSession struct {
	pandaLogin  pandaLoginState
	pandaRemote remotePandaAccount
	pandaMedia  atomic.Pointer[http.Client]
}

// Tabs using the same hub must update the same credentials its clients read.
type liveCookies struct {
	cookieMu             sync.RWMutex
	douyuPersistMu       sync.Mutex
	huyaCookieStr        string
	douyuCookieStr       string
	huyaLoggedIn         bool
	douyuLoggedIn        bool
	douyuCookieUpdatedAt time.Time
	overseas             map[livepkg.Platform][]dy.Cookie
}

// liveApp holds all runtime state for MyLive (modeLive).
type liveApp struct {
	profile *pandaProfilePanel
	*pandaSession
	hub           *livehub.Hub
	ytSvc         yt.Service
	session       context.Context
	cancelSession context.CancelFunc
	svc           liveService
	follows       *livepkg.FollowStore
	httpClient    *http.Client
	mediaClient   *http.Client
	img           *images
	err           string

	// The overseas platforms' clients (livepkg.Overseas), through overseasProxy.
	overseasProxy  netproxy.Resolver
	overseasClient *http.Client
	overseasMedia  *http.Client

	*liveCookies

	windows   []*liveWindow
	nextWinID uint64

	// Multi-pane stage state
	layout                 liveGridLayout
	layoutFixed            bool    // picked in the toolbar: closing a room leaves its pane empty (#1871)
	colPct                 float32 // 20..80 (percent for SplitPercent; 50 = 0.5 ratio)
	rowPct                 float32 // 20..80 (percent for SplitVerticalPercent; 50 = 0.5 ratio)
	focusedSlot            int     // 0..8
	maximizedSlot          int     // -1 = none, 0..8 = temporarily maximized cell
	fullscreenRestoresGrid bool    // entering fullscreen from multi-cell grid temporarily set maximizedSlot
	soloSlot               int     // -1 = off, 0..8 = solo audio slot
	globalMuted            bool
	autoHighest            bool
	danmakuOn              bool
	dmSettingsOpen         bool
	chatOpen               bool
	dyChat                 *liveWebPage            // the signed-in Douyin room page: the focused room's, or the last send's
	pipSlot                int                     // the cell 小窗 plays, -1 for none
	cells                  [liveMaxCells]*liveCell // Moving a room keeps its player and in-flight callbacks together.

	// A delete asked once: its button's key and when (liveConfirmBtn).
	confirmKey string
	confirmAt  time.Time

	// Sidebar state
	sidebarCollapsed bool
	rawInput         string
	inputBox         ui.Handle
	customName       string
	nameBox          ui.Handle
	inputPlatform    livepkg.Platform // "" = auto
	focusSearch      bool
	inputGroup       string // liveAutoGroupValue = auto
	pendingRoomID    string
	resolving        bool
	resolveGen       int
	resolveCancel    context.CancelFunc
	ytEnrichCtx      context.Context
	ytEnrichCancel   context.CancelFunc
	inputHint        string
	inputBrowserURL  string

	searchQuery    string
	searchBox      ui.Handle
	platformFilter livepkg.Platform // "" = all
	onlyLive       bool
	sortCustom     bool
	channelList    ui.ListState

	addingGroup      bool
	newGroupName     string
	newGroupBox      ui.Handle
	renamingGroup    string
	renameGroupValue string
	renameGroupBox   ui.Handle

	editingChanID    string
	editingChanName  string
	editingChanBox   ui.Handle
	editingChanGroup string

	// Search results or one page of PandaLive recommendations / site follows.
	discoverOpen         bool
	discoverBusy         bool
	discoverGen          int
	discoverKeyword      string
	discoverPandaPage    int // 0 for an unpaged keyword search
	discoverHasMore      bool
	discoverErr          string
	discoverNeedVerify   bool
	discoverNeedLogin    bool
	discoverVerifiedKw   string
	discoverResults      []livepkg.SearchRoom
	discoverList         ui.ListState
	pandaGrid            ui.ListState
	pandaFollowing       bool
	bookmarks            pandaBookmarks
	pandaBalance         pandaBalanceState
	pandaFollowingCancel context.CancelFunc
	pandaAdultOnly       bool
	pandaSignedIn        bool
	pandaSessionVerified bool

	shelf       int     // what the sidebar lists: liveDockFollows, liveDockHot or liveDockHistory
	hot         liveHot // live_hot_1494.go
	historyList ui.ListState
	hall        liveHall // live_hall_1680.go

	off          []livepkg.Platform // the platforms switched off (live_platforms_1945.go)
	listedOff    []livepkg.Platform // those the lists were last loaded without
	platformMenu bool

	// Drag-to-partition state
	drag liveChanDragTrack

	// A room dropped on another pane, moved there as the next frame begins
	moveCell *liveCell
	moveTo   int

	drawer liveDrawer // 快速换台 in 全屏 (live_hub_drawer.go)

	// Live status polling
	statuses      map[string]livepkg.RoomStatus
	account       liveAccountFollows // live_account_follows.go
	checking      bool
	checkGen      int
	checkCancel   context.CancelFunc
	lastCheckAt   time.Time
	initialLoaded bool
	modeSuspended bool

	// Auth modal state (live_hub_auth.go)
	auth liveAuthUI
}

// newLiveGrid restores each slot's volume and the 全部弹幕 preference (#1193).
func (a *app) newLiveGrid() *liveApp {
	l := newLiveApp(!a.liveDanmakuOff)
	l.off = a.livePlatformsOff()
	l.listedOff = l.off
	for i, cell := range l.cells {
		cell.volume = a.liveInitialVolume(i)
	}
	return l
}

func newLiveApp(danmakuOn bool) *liveApp {
	session, cancel := context.WithCancel(context.Background())
	l := &liveApp{
		pandaSession: &pandaSession{},
		liveCookies:  &liveCookies{overseas: make(map[livepkg.Platform][]dy.Cookie)},
		session:      session, cancelSession: cancel,
		layout:        liveLayout1x1,
		colPct:        50,
		rowPct:        50,
		focusedSlot:   0,
		maximizedSlot: -1,
		soloSlot:      -1,
		pipSlot:       -1,
		autoHighest:   true,
		danmakuOn:     danmakuOn,
		inputGroup:    liveAutoGroupValue,
		statuses:      map[string]livepkg.RoomStatus{},
	}
	for i := range l.cells {
		l.cells[i] = newLiveCell(i)
	}
	return l
}

func (a *app) liveDir() string {
	if a.settingsFile == "" {
		return ""
	}
	return filepath.Dir(a.settingsFile)
}

func (a *app) liveFollowsPath() string {
	dir := a.liveDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, liveFollowsFile)
}

func (a *app) liveCookiePath(p livepkg.Platform) string {
	dir := a.liveDir()
	if dir == "" {
		return ""
	}
	if _, site := liveAuthURLAndSite(p); site == "" {
		return ""
	}
	return filepath.Join(dir, string(p)+"-cookies.json")
}

func parseCookieHeaderFromBytes(raw []byte) (header string, loggedIn bool) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return "", false
	}
	var list []dy.Cookie
	if json.Unmarshal([]byte(trimmed), &list) == nil && len(list) > 0 {
		return formatCookiePairs(list)
	}
	var env struct {
		Cookie  string      `json:"cookie"`
		Cookies []dy.Cookie `json:"cookies"`
	}
	if json.Unmarshal([]byte(trimmed), &env) == nil {
		if len(env.Cookies) > 0 {
			return formatCookiePairs(env.Cookies)
		}
		if s := strings.TrimSpace(env.Cookie); s != "" {
			return s, true
		}
	}
	if parsed, err := tiktok.ParseImportedCookies(trimmed); err == nil && len(parsed) > 0 {
		return formatCookiePairs(parsed)
	}
	if strings.Contains(trimmed, "=") && !strings.HasPrefix(trimmed, "{") && !strings.HasPrefix(trimmed, "[") {
		return trimmed, true
	}
	return "", false
}

func formatCookiePairs(list []dy.Cookie) (string, bool) {
	seen := make(map[string]bool, len(list))
	parts := make([]string, 0, len(list))
	for _, ck := range list {
		name := strings.TrimSpace(ck.Name)
		val := strings.TrimSpace(ck.Value)
		if name == "" || val == "" || seen[name] {
			continue
		}
		seen[name] = true
		parts = append(parts, name+"="+val)
	}
	if len(parts) == 0 {
		return "", false
	}
	return strings.Join(parts, "; "), true
}

// huyaChatCookies are the cookies of a saved 虎牙 login that www.huya.com's own
// page would send now. The web login saves every *.huya.com host's, some under
// one name with other values, and Huya checks the whole string a chat message
// carries (#1564). Pasted ones without a domain stay.
func huyaChatCookies(list []dy.Cookie, now time.Time) []dy.Cookie {
	return slices.DeleteFunc(slices.Clone(list), func(ck dy.Cookie) bool {
		domain := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(ck.Domain), "."))
		return domain != "" && domain != "huya.com" && domain != "www.huya.com" || ck.Expires > 0 && ck.Expires <= now.Unix()
	})
}

func (l *liveApp) reloadDiskCookies(a *app) {
	var hyStr, dyuStr string
	var hyIn, dyuIn bool
	var dyuAt time.Time
	if p := a.liveCookiePath(livepkg.PlatformHuya); p != "" {
		if b, err := securestore.ReadFile(p); err == nil {
			var list []dy.Cookie
			if json.Unmarshal(b, &list) == nil { // as liveSaveCookies writes it
				hyStr, hyIn = formatCookiePairs(huyaChatCookies(list, time.Now()))
			} else {
				hyStr, hyIn = parseCookieHeaderFromBytes(b)
			}
		}
	}
	if p := a.liveCookiePath(livepkg.PlatformDouyu); p != "" {
		if b, err := securestore.ReadFile(p); err == nil {
			dyuStr, dyuIn = parseCookieHeaderFromBytes(b)
			if dyuIn {
				if st, serr := os.Stat(p); serr == nil {
					dyuAt = st.ModTime()
				}
			}
		}
	}
	overseas := make(map[livepkg.Platform][]dy.Cookie)
	for _, p := range []livepkg.Platform{livepkg.PlatformTwitch, livepkg.PlatformSOOP} {
		if b, err := securestore.ReadFile(a.liveCookiePath(p)); err == nil {
			overseas[p] = parseLiveCookieListBytes(b, "")
		}
	}
	l.cookieMu.Lock()
	l.overseas = overseas
	l.huyaCookieStr, l.huyaLoggedIn = hyStr, hyIn
	l.douyuCookieStr, l.douyuLoggedIn = dyuStr, dyuIn
	l.douyuCookieUpdatedAt = dyuAt
	l.cookieMu.Unlock()
}

func (l *liveApp) overseasCredential(p livepkg.Platform) string {
	l.cookieMu.RLock()
	defer l.cookieMu.RUnlock()
	_, credential := livehub.OverseasLogin(p, l.overseas[p])
	return credential
}

func (l *liveApp) huyaCookies() string {
	l.cookieMu.RLock()
	defer l.cookieMu.RUnlock()
	return l.huyaCookieStr
}

func (l *liveApp) douyuCookies() string {
	l.cookieMu.RLock()
	defer l.cookieMu.RUnlock()
	return l.douyuCookieStr
}

func (l *liveApp) douyuCookiesUpdatedAt() time.Time {
	l.cookieMu.RLock()
	defer l.cookieMu.RUnlock()
	return l.douyuCookieUpdatedAt
}

func (a *app) livePlatformLoggedIn(l *liveApp, p livepkg.Platform) bool {
	if a.liveAnonymous {
		return false
	}
	switch p {
	case livepkg.PlatformBili:
		return a.bili != nil && (a.bili.signedIn || a.bili.svc != nil && a.bili.svc.LoggedIn())
	case livepkg.PlatformDouyin:
		signedIn, _ := a.douyinAccountState()
		return signedIn || a.c != nil && a.c.SignedIn()
	case livepkg.PlatformYouTube:
		return a.yt != nil && a.yt.svc != nil && a.yt.svc.HasSession()
	}
	if l == nil {
		return false
	}
	switch p {
	case livepkg.PlatformHuya:
		l.cookieMu.RLock()
		defer l.cookieMu.RUnlock()
		return l.huyaLoggedIn
	case livepkg.PlatformDouyu:
		l.cookieMu.RLock()
		defer l.cookieMu.RUnlock()
		return l.douyuLoggedIn
	case livepkg.PlatformPandaLive:
		return l.pandaAccount() != ""
	case livepkg.PlatformTwitch, livepkg.PlatformSOOP:
		return l.overseasCredential(p) != ""
	default:
		return false
	}
}

func (a *app) liveLoggedInCount(l *liveApp) int {
	n := 0
	for _, p := range liveAccountPlatforms {
		if a.livePlatformLoggedIn(l, p) {
			n++
		}
	}
	return n
}

// Route PandaLive hosts reached by mixed-platform loaders through the overseas proxy.
// Other MyLive hosts keep MyGo's existing system routing.
func (l *liveApp) proxyFor(req *http.Request) (*url.URL, error) {
	host := strings.ToLower(req.URL.Hostname())
	if host == "127.0.0.1" || host == "::1" || host == "localhost" {
		return nil, nil
	}
	if host == "chat-ws.neolive.kr" ||
		host == "pandalive.co.kr" || strings.HasSuffix(host, ".pandalive.co.kr") ||
		host == "live-video.net" || strings.HasSuffix(host, ".live-video.net") {
		return l.overseasProxy.Proxy(req)
	}
	return mygonetproxy.Proxy(req)
}

// ensureLive lazily constructs the MyLive singleton backed by *livehub.Hub.
func (a *app) ensureLive() *liveApp {
	if a.ml != nil {
		return a.ml
	}
	if a.host != nil {
		a.ml = a.browserNewLiveInstance()
		return a.ml
	}
	l := a.newLiveGrid()

	tr := mygonetproxy.Transport().Clone()
	tr.Proxy = l.proxyFor
	tr.TLSClientConfig = &tls.Config{CipherSuites: livepkg.LegacyCipherSuites()}
	hc := &http.Client{Transport: tr, Timeout: 12 * time.Second}
	mediaTr := tr.Clone()
	mediaTr.ResponseHeaderTimeout = 20 * time.Second
	l.httpClient = hc
	l.mediaClient = &http.Client{Transport: mediaTr}

	// The overseas platforms go through the overseas proxy, as TikTok and
	// YouTube do; applyProxySetting keeps it current.
	_ = l.overseasProxy.Set(a.proxyURL)
	overseasTr := netproxy.NewTransport(l.overseasProxy.Proxy)
	l.overseasClient = &http.Client{Transport: overseasTr, Timeout: 12 * time.Second}
	l.overseasMedia = &http.Client{Transport: overseasTr.Clone()}

	cfg := livehub.Config{
		HTTPClient:         hc,
		OverseasHTTPClient: l.overseasClient,
		FollowsPath:        a.liveFollowsPath(),
		DouyinWSSign: func(ctx context.Context, _, _, stub string) (string, error) {
			return a.signGuestLiveStub(ctx, stub)
		},
	}
	if a.liveAnonymous {
		cfg.Douyin = dy.NewGuest(tr.Clone())
		cfg.Bili = bili.New(bili.Config{HTTPClient: hc})
		l.ytSvc = yt.New(yt.Config{HTTPClient: &http.Client{Transport: overseasTr}})
	} else {
		l.reloadDiskCookies(a)
		cfg.HuyaCookies = l.huyaCookies
		cfg.DouyuCookies = l.douyuCookies
		cfg.TwitchToken = func() string { return l.overseasCredential(livepkg.PlatformTwitch) }
		cfg.SOOPCookies = func() string { return l.overseasCredential(livepkg.PlatformSOOP) }
		cfg.DouyuCookiesUpdated = a.liveMergeDouyuCookies
		cfg.DouyuCookiesUpdatedAt = l.douyuCookiesUpdatedAt
		cfg.Bili = a.ensureBili().svc
		cfg.Douyin = a.defaultClient()
		cfg.DouyinGuest = func() bool { return a.hub.Pause().For(hub.Live) }
		cfg.DouyinChat = func(ctx context.Context, webRID, text string) (dy.LiveMessage, error) {
			return ctx.Value(liveDouyinChat{}).(livehub.DouyinChatSender)(ctx, webRID, text)
		}
		l.ytSvc = a.ensureYT().svc
	}
	cfg.DesktopProviders = []livepkg.Provider{youtube.New(l.ytSvc)}
	newHub := a.newLiveHub
	if newHub == nil {
		newHub = livehub.New
	}
	h, err := newHub(cfg)
	if err != nil {
		l.err = err.Error()
	} else {
		l.hub = h
		l.svc = h
	}
	if a.newLiveService != nil {
		l.svc = a.newLiveService(cfg, l.hub)
	}
	if h != nil && h.Follows() != nil {
		l.follows = h.Follows()
	} else {
		st, _ := livepkg.NewFollowStore(a.liveFollowsPath())
		l.follows = st
	}
	l.initImages(a)
	if !a.liveAnonymous && a.c != nil && a.c.SignedIn() {
		a.signedIn = true
	}
	a.ml = l
	a.applyPandaRoute(l, false)
	return l
}

func (l *liveApp) initImages(a *app) {
	hc := l.httpClient
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Second}
	}
	im := newImages(func(rawURL string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", livepkg.DesktopUA)
		client := hc
		if u, perr := url.Parse(rawURL); perr == nil {
			host := strings.ToLower(u.Hostname())
			switch {
			case livepkg.OverseasImageHost(host) || liveOverseasImage(host):
				client = l.overseasClient
			case strings.Contains(host, "hdslb.com") || strings.Contains(host, "bilibili.com"):
				req.Header.Set("Referer", "https://live.bilibili.com/")
			case strings.Contains(host, "huya.com") || strings.Contains(host, "msstatic.com"):
				req.Header.Set("Referer", "https://www.huya.com/")
			case strings.Contains(host, "douyu"):
				req.Header.Set("Referer", "https://www.douyu.com/")
			case strings.Contains(host, "douyin") || strings.Contains(host, "byteimg"):
				req.Header.Set("Referer", "https://live.douyin.com/")
			case host == "pandalive.co.kr" || strings.HasSuffix(host, ".pandalive.co.kr"):
				client = l.overseasClient
				req.Header.Set("Referer", "https://www.pandalive.co.kr/")
			}
		}
		if remote := l.pandaMedia.Load(); remote != nil && req.URL.Hostname() == "127.0.0.1" {
			client = remote
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("image http %d", resp.StatusCode)
		}
		return io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	}, a.post)
	if a.cacheDir != "" {
		im.cacheDir = filepath.Join(a.cacheDir, "live-covers")
	}
	im.releasePixels = a.win != nil
	l.img = im
}

// streamClient is the client a room on p streams its media through.
func (l *liveApp) streamClient(p livepkg.Platform) *http.Client {
	if p == livepkg.PlatformPandaLive {
		if remote := l.pandaMedia.Load(); remote != nil {
			return remote
		}
	}
	if p == livepkg.PlatformYouTube || livepkg.Overseas(p) {
		return l.overseasMedia
	}
	return l.mediaClient
}

func (a *app) liveEnsureActiveLoaded() {
	l := a.ensureLive()
	// A list, status or playback request can invalidate a private session
	// even when the sidebar is hidden.
	if l.pandaSignedIn && (!a.livePlatformLoggedIn(l, livepkg.PlatformPandaLive) || l.pandaSessionVerified && !l.pandaVerified()) {
		if !l.pandaRemote.enabled && !a.livePlatformLoggedIn(l, livepkg.PlatformPandaLive) {
			a.livePandaLoginExpired(l)
		}
		a.liveRefreshPandaRooms()
	}
	wasSuspended := l.modeSuspended
	l.modeSuspended = false
	if !l.discoverOpen && l.shelf != liveDockHot {
		if l.initialLoaded {
			a.landInstance(l)
		} else {
			a.startInstance(l)
		}
		if l.shelf == liveDockHot { // 启动页, or 我的订阅 is hidden
			a.liveReloadHot(l)
		}
	}
	if !l.initialLoaded {
		l.initialLoaded = true
		if a.liveWantsStatusPoll(l) {
			a.liveRefreshStatuses()
		}
	}
	if wasSuspended {
		for i, cell := range l.cells {
			if cell.hasRoom() && cell.occludedSuspended && !a.liveCellIsOccluded(l, i) {
				a.liveResumeOccludedCell(cell)
			}
		}
	}
}

func (a *app) liveDetachCellSurfaces() {
	if a.ml == nil {
		return
	}
	for _, cell := range a.ml.cells {
		cell.menuOpen = ""
		cell.surface.hide()
		cell.surface.player = nil
	}
}

func (a *app) liveSuspend() {
	if a.yt != nil {
		a.ytCloseLogin()
		a.yt.accountOpen = false
	}
	if a.ml != nil {
		l := a.ml
		l.closePandaProfile()
		a.liveCloseAuthDialog()
		a.liveClosePip()
		l.modeSuspended = true
		if l.dyChat != nil && !l.dyChat.sending() {
			a.setMyLiveDouyinPage(l, "") // the account leaves the room with the viewer
		}
		l.dmSettingsOpen = false
		for _, cell := range l.cells {
			cell.stopChatTranslation()
			cell.menuOpen = ""
			cell.surface.hide()
			cell.surface.player = nil
			if cell.hasRoom() && (cell.pl.vp != nil || cell.loading || cell.wsCancel != nil) {
				cell.suspendForOcclusion()
				cell.stopDanmaku()
			}
		}
		if l.img != nil && len(l.windows) == 0 {
			l.img.clear()
		}
	}
	a.dropPicture(modeLive)
}

// Signed playback plans and pending results belong to the previous session.
// Replace every tab, including suspended ones, before any room can reconnect.
func (a *app) setLiveAnonymous(on bool) {
	if a.liveAnonymous == on {
		return
	}
	a.liveAnonymous = on
	a.saveSettings()
	current := a.ml
	old := map[*liveApp]bool{current: true, a.browser.sharedML: true}
	for _, tab := range a.browser.tabs {
		old[tab.ml] = true
	}
	delete(old, nil)
	if len(old) == 0 {
		return
	}
	for l := range old {
		a.ml = l
		a.liveClose()
	}
	a.browser.sharedML = nil
	for _, tab := range a.browser.tabs {
		if tab.ml == nil {
			continue
		}
		active := tab.ml == current
		tab.ml = a.browserNewLiveInstance()
		if active {
			a.ml = tab.ml
		}
	}
	if current != nil && a.ml == nil {
		a.ensureLive()
	}
	if a.mode == modeLive {
		a.liveEnsureActiveLoaded()
	}
}

func (a *app) liveClose() {
	a.liveCloseAllWindows()
	a.liveSuspend()
	if a.ml != nil {
		a.ml.pandaLogin.cancelRestore()
		a.ml.pandaRemote.stop()
		if a.ml.hub != nil {
			a.ml.hub.SetRemotePanda(nil)
		}
		a.ml.cancelPandaFollowing()
		a.ml.bookmarks.reset()
		a.ml.pandaBalance.reset()
		if svc := a.ml.service(); svc != nil {
			svc.SignOutPandaLive()
		}
		if a.ml.cancelSession != nil {
			a.ml.cancelSession()
		}
		a.ml.cancelResolve()
		a.ml.cancelYTEnrichment()
		if a.ml.checkCancel != nil {
			a.ml.checkCancel()
		}
		for i := range a.ml.cells {
			a.ml.cells[i].clearRoom()
		}
		if a.ml.follows != nil {
			_ = a.ml.follows.Save()
		}
		if a.ml.dyChat != nil {
			a.ml.dyChat.closeWeb()
		}
	}
	a.ml = nil
}

func (a *app) liveModalOpen() bool {
	return a.mode == modeLive && (a.ml != nil && (a.ml.auth.open || a.ml.profile != nil) || a.yt != nil && (a.yt.loginOpen || a.yt.accountOpen || a.yt.verify != nil))
}

func (l *liveApp) inputFocused(c *ui.Context) bool {
	if l == nil {
		return false
	}
	if c.Focused(l.inputBox) || c.Focused(l.nameBox) || c.Focused(l.searchBox) ||
		c.Focused(l.newGroupBox) || c.Focused(l.renameGroupBox) || c.Focused(l.editingChanBox) ||
		c.Focused(l.auth.cookieBox) || c.Focused(l.hall.box) {
		return true
	}
	for i := range l.cells {
		if c.Focused(l.cells[i].chatBox) || c.Focused(l.cells[i].pandaKeyBox) {
			return true
		}
	}
	return false
}

func (a *app) liveEscape() bool {
	l := a.ml
	if l == nil {
		return false
	}
	if l.bookmarks.menu != nil {
		l.bookmarks.menu = nil
		return true
	}
	if l.profile != nil {
		l.closePandaProfile()
		return true
	}
	if l.auth.open {
		a.liveCloseAuthDialog()
		return true
	}
	if focused := l.cells[l.focusedPlaySlot()]; focused != nil && focused.scOpen {
		focused.scOpen = false
		return true
	}
	if l.maximizedSlot >= 0 && l.maximizedSlot < len(l.cells) {
		if l.cells[l.maximizedSlot].scOpen {
			l.cells[l.maximizedSlot].scOpen = false
			return true
		}
	} else {
		for i := range min(l.layout.visibleCount(), len(l.cells)) {
			if l.cells[i].scOpen {
				l.cells[i].scOpen = false
				return true
			}
		}
	}
	if l.addingGroup || l.renamingGroup != "" {
		l.cancelGroupEdit()
		return true
	}
	if l.editingChanID != "" || l.confirmKey != "" && a.clockNow().Sub(l.confirmAt) < liveConfirmFor {
		l.editingChanID = ""
		l.confirmKey = ""
		return true
	}
	if l.discoverOpen {
		l.leaveDiscover()
		return true
	}
	if a.enlarged() {
		a.liveExitFullScreen()
		return true
	}
	if l.hall.open {
		l.hall.open = false
		return true
	}
	if l.maximizedSlot >= 0 {
		l.maximizedSlot = -1
		l.fullscreenRestoresGrid = false
		return true
	}
	return false
}

// Refresh the visible discovery page or the subscription statuses. Only the
// separate per-cell reload action (R) is allowed to reconnect a playing stream.
func (a *app) livePageRefresh() (string, bool, func()) {
	l := a.ml
	if l == nil {
		return "", false, nil
	}
	if l.discoverOpen {
		return "刷新列表", l.discoverBusy || l.resolving, func() {
			// Paging normally fills the search field with the submitted query. Keep
			// any edits made since that search when refreshing the same page.
			input, pending, hint := l.rawInput, l.pendingRoomID, l.inputHint
			a.liveLoadDiscover(l.discoverKeyword, l.discoverPandaPage)
			l.rawInput, l.pendingRoomID, l.inputHint = input, pending, hint
		}
	}
	if l.hall.open {
		return "刷新直播大厅", l.hall.rooms.busy, func() { a.liveReloadHall(l) }
	}
	if l.shelf == liveDockHot && !l.pandaFollowsOpen() {
		return "刷新热门直播", l.hot.busy, func() { a.liveReloadHot(l) }
	}
	return "刷新开播状态", l.checking, a.liveRefreshStatuses
}

func (a *app) liveKeys(c *ui.Context) {
	l := a.ml
	if l == nil || l.inputFocused(c) || c.FocusTakesText() {
		return
	}
	soloKeys := [liveMaxCells]ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9}
	for idx, k := range soloKeys {
		slotIdx := idx
		c.OnShortcut(0, k, func() {
			if !c.ShortcutRepeated() {
				a.liveToggleSolo(slotIdx)
			}
		})
	}
	c.OnShortcut(0, ui.KeyM, func() {
		if !c.ShortcutRepeated() && a.livePlaying() {
			a.liveToggleFocusedMute()
		}
	})
	c.OnShortcut(0, ui.KeyR, func() {
		if !c.ShortcutRepeated() {
			a.liveReloadCell(l.focusedSlot)
		}
	})
	c.OnShortcut(liveRotateKey.mods, liveRotateKey.key, func() {
		if !c.ShortcutRepeated() && a.livePlaying() && !a.pipOn {
			a.liveRotateCell(l.cells[l.focusedPlaySlot()])
		}
	})
	c.OnShortcut(liveResetRotationKey.mods, liveResetRotationKey.key, func() {
		if !c.ShortcutRepeated() && a.livePlaying() && !a.pipOn {
			a.liveResetCellRotation(l.cells[l.focusedPlaySlot()])
		}
	})
	c.OnShortcut(0, ui.KeyTab, func() {
		if !c.ShortcutRepeated() {
			vis := l.layout.visibleCount()
			if vis > 1 && l.maximizedSlot < 0 {
				l.focusedSlot = (l.focusedSlot + 1) % vis
			}
		}
	})
	if !a.livePlaying() {
		return
	}
	// X opens or closes 互动 as MyBili's and 红果's side panels do; Enter
	// opens it on the focused cell with the cursor in its 弹幕 box.
	c.OnShortcut(0, ui.KeyX, func() {
		if !c.ShortcutRepeated() && (l.chatOpen || l.cells[l.focusedPlaySlot()].supportsDanmaku()) {
			l.chatOpen = !l.chatOpen
		}
	})
	c.OnShortcut(0, ui.KeyEnter, func() {
		if c.ShortcutRepeated() || !l.cells[l.focusedPlaySlot()].supportsDanmaku() {
			return
		}
		l.chatOpen = true
		l.cells[l.focusedPlaySlot()].chatBox.RequestFocus(c)
	})
	c.OnShortcut(0, ui.KeyB, func() {
		if !c.ShortcutRepeated() {
			a.liveToggleCellDanmaku(l.focusedPlaySlot())
		}
	})
	c.OnShortcut(0, ui.KeyD, func() {
		if !c.ShortcutRepeated() {
			a.liveToggleDelayMenu(l.cells[l.focusedPlaySlot()])
		}
	})
	c.OnShortcut(0, ui.KeyP, func() {
		if !c.ShortcutRepeated() {
			a.liveTogglePip(l.focusedPlaySlot())
		}
	})
	c.OnShortcut(0, ui.KeyF, func() {
		if !c.ShortcutRepeated() {
			a.liveToggleFullScreen(l.focusedPlaySlot())
		}
	})
	for _, k := range a.bound(actFullscreen).combos {
		c.OnShortcut(k.mods, k.key, func() {
			if !c.ShortcutRepeated() {
				a.liveToggleFullScreen(l.focusedPlaySlot())
			}
		})
	}
	a.volumeKeys(c, !a.arrowsRebound(), func(d float64) { a.liveNudgeCellVolume(l.focusedPlaySlot(), d) })
}

// leaveDiscover goes from 全网搜索's results back to the subscriptions, the
// words typed for it gone, as they would filter the subscriptions to none.
func (l *liveApp) leaveDiscover() {
	l.bookmarks.menu = nil
	l.cancelPandaFollowing()
	l.pandaFollowing = false
	l.discoverOpen = false
	l.discoverGen++
	l.discoverBusy = false
	l.discoverPandaPage = 0
	l.discoverKeyword = ""
	l.discoverResults = nil
	l.discoverList = ui.ListState{}
	l.discoverHasMore = false
	l.discoverErr = ""
	l.pandaGrid = ui.ListState{}
	l.rawInput = ""
	l.searchQuery = ""
	l.pendingRoomID = ""
	l.inputHint = ""
	l.inputBrowserURL = ""
}

// --- Smart Input & Subscription Store Actions ---

func (l *liveApp) statusKey(ch livepkg.Channel) string {
	if ch.ID != "" {
		return ch.ID
	}
	return string(ch.Platform) + ":" + strings.TrimSpace(ch.RoomID)
}

func (l *liveApp) roomStatus(ch livepkg.Channel) (livepkg.RoomStatus, bool) {
	if l == nil || l.statuses == nil {
		return livepkg.RoomStatus{}, false
	}
	if st, ok := l.statuses[ch.ID]; ok && ch.ID != "" {
		return st, true
	}
	st, ok := l.statuses[string(ch.Platform)+":"+strings.TrimSpace(ch.RoomID)]
	return st, ok
}

func (l *liveApp) service() liveService {
	if l == nil {
		return nil
	}
	if l.svc != nil {
		return l.svc
	}
	if l.hub != nil {
		return l.hub
	}
	return nil
}

func (a *app) liveHasFollowAccount(l *liveApp) bool {
	return slices.ContainsFunc(liveAccountPlatforms, func(p livepkg.Platform) bool {
		return a.livePlatformLoggedIn(l, p)
	})
}

// liveWantsStatusPoll: there are subscriptions to check, or a signed-in
// account whose followed rooms on air the list shows.
func (a *app) liveWantsStatusPoll(l *liveApp) bool {
	return l.follows != nil && len(l.follows.List()) > 0 || a.liveHasFollowAccount(l)
}

// liveRefreshStatuses checks the subscriptions' rooms and asks each
// signed-in account which rooms it follows are on air (#767).
func (a *app) liveRefreshStatuses() {
	l := a.ensureLive()
	svc := l.service()
	if svc == nil || l.follows == nil || l.checking {
		return
	}
	off := a.livePlatformsOff()
	channels := slices.DeleteFunc(l.follows.List(), func(ch livepkg.Channel) bool { return slices.Contains(off, ch.Platform) })
	pandaName, pandaVerified, pandaRemote := l.pandaAccount(), l.pandaVerified(), l.pandaRemote.enabled
	if slices.Contains(off, livepkg.PlatformPandaLive) {
		pandaName = ""
	}
	l.checking = true
	l.checkGen++
	gen := l.checkGen
	ctx, cancel := context.WithTimeout(l.session, 20*time.Second)
	l.checkCancel = cancel
	includeAccounts := !a.liveAnonymous

	go func() {
		var res map[string]livepkg.RoomStatus
		var wg sync.WaitGroup
		if len(channels) > 0 {
			wg.Go(func() { res = svc.CheckStatuses(ctx, channels) })
		}
		var panda livepkg.AccountFollows
		var bookmarks map[string]bool
		if includeAccounts && pandaName != "" {
			bookmarks = make(map[string]bool)
			wg.Go(func() { panda = livePandaAccountFollows(ctx, svc, pandaVerified, bookmarks) })
		}
		var followed []livepkg.AccountFollows
		if includeAccounts {
			followed = svc.AccountFollows(ctx, off...)
		}
		wg.Wait()
		cancel()
		a.post(func() {
			if a.ml != l || l.checkGen != gen {
				return
			}
			l.checking = false
			l.checkCancel = nil
			l.lastCheckAt = a.clockNow()
			if l.statuses == nil {
				l.statuses = make(map[string]livepkg.RoomStatus, len(res))
			}
			groups := l.follows.Groups()
			for k, st := range res {
				l.statuses[k] = st
			}
			if pandaName != "" && l.pandaRemote.enabled == pandaRemote && l.pandaAccount() == pandaName && l.pandaVerified() == pandaVerified {
				followed = append(followed, panda)
				if panda.Sync == livepkg.FollowSynced {
					l.bookmarks.ids = bookmarks
				}
			}
			l.account.update(followed, groups, l.statuses)
			// Enrich unlocked channel remarks and auto-matched groups when fresh metadata arrives.
			for _, ch := range l.follows.List() {
				st, ok := l.roomStatus(ch)
				if !ok {
					continue
				}
				wantName := ""
				if !ch.RemarkLocked && strings.TrimSpace(st.Anchor) != "" {
					defPrefix := livePlatformLabel(ch.Platform) + " " + ch.RoomID
					rawPrefix := string(ch.Platform) + " " + ch.RoomID
					if ch.Name == "" || ch.Name == defPrefix || ch.Name == rawPrefix {
						wantName = strings.TrimSpace(st.Anchor)
					}
				}
				wantGroup := ""
				if !ch.GroupLocked && (st.Category != "" || st.Title != "") {
					if matched := livepkg.MatchGroup(st.Category, st.Title, st.Anchor, groups); matched != "" && matched != ch.Group {
						wantGroup = matched
					}
				}
				if wantName != "" || wantGroup != "" {
					_, _, _ = l.follows.Update(ch.ID, func(c *livepkg.Channel) {
						if wantName != "" {
							c.Name = wantName
						}
						if wantGroup != "" {
							c.Group = wantGroup
						}
					})
				}
			}
		})
	}()
}

func (a *app) liveFilterPlatform(p livepkg.Platform) {
	l := a.ml
	l.bookmarks.menu = nil
	l.cancelGroupEdit()
	l.confirmKey = ""
	l.pandaFollowing = false
	l.platformFilter = p
	if p == livepkg.PlatformPandaLive {
		if !l.pandaSessionVerified {
			l.pandaAdultOnly = l.pandaVerified()
		}
		a.liveLoadDiscover("", 1)
		return
	}
	if l.discoverOpen && l.discoverKeyword != "" {
		a.liveRunSearch(l.discoverKeyword)
		return
	}
	if l.discoverOpen {
		l.leaveDiscover()
	}
	if l.shelf == liveDockHot && l.hot.platform != p {
		a.liveReloadHot(l)
	}
}

func (l *liveApp) pandaVerified() bool {
	if l.pandaRemote.enabled {
		return l.pandaRemote.verified && l.pandaRemote.name != ""
	}
	svc := l.service()
	return svc != nil && svc.PandaLiveVerified()
}

func (a *app) livePandaBrowse(adultOnly bool) {
	l := a.ensureLive()
	l.pandaFollowing = false
	l.pandaAdultOnly = adultOnly
	kw := ""
	if adultOnly && l.platformFilter == livepkg.PlatformPandaLive && l.discoverOpen {
		kw = l.discoverKeyword
	}
	a.liveLoadDiscover(kw, 1)
}

func (a *app) liveClearSearch() {
	l := a.ml
	l.cancelResolve()
	l.rawInput, l.searchQuery, l.pendingRoomID, l.inputHint, l.inputBrowserURL = "", "", "", "", ""
	if l.platformFilter == livepkg.PlatformPandaLive && l.discoverOpen {
		if l.discoverKeyword != "" {
			a.liveLoadDiscover("", 1)
		}
		return
	}
	l.leaveDiscover()
}

func (a *app) liveRunSearch(keyword string) {
	a.liveLoadDiscover(keyword, 0)
}

func (a *app) liveLoadDiscover(keyword string, pandaPage int) {
	l := a.ensureLive()
	l.bookmarks.menu = nil
	l.cancelGroupEdit()
	l.confirmKey = ""
	kw := strings.TrimSpace(keyword)
	l.cancelPandaFollowing()
	following := l.pandaFollowing && kw == "" && pandaPage > 0
	l.pandaFollowing = following
	if pandaPage > 0 {
		l.platformFilter = livepkg.PlatformPandaLive
		l.rawInput, l.pendingRoomID, l.inputHint = kw, "", ""
	} else if kw == "" {
		l.leaveDiscover()
		return
	}
	plat, off := l.platformFilter, a.livePlatformsOff()
	adultOnly := plat == livepkg.PlatformPandaLive && !following && l.pandaAdultOnly
	if adultOnly {
		pandaPage = max(1, pandaPage)
	}
	l.discoverOpen = true
	l.discoverBusy = false
	l.discoverErr = ""
	l.discoverResults = nil
	l.discoverList = ui.ListState{}
	l.pandaGrid = ui.ListState{}
	l.discoverNeedVerify = false
	l.discoverNeedLogin = false
	if l.discoverKeyword != kw {
		l.discoverVerifiedKw = ""
	}
	l.discoverKeyword = kw
	l.discoverPandaPage = pandaPage
	l.discoverHasMore = false
	l.discoverGen++
	gen := l.discoverGen
	svc := l.service()
	if svc == nil {
		l.discoverErr = tl("直播服务未就绪")
		return
	}
	var account string
	if plat == "" || plat == livepkg.PlatformPandaLive {
		account = l.pandaAccount()
		l.pandaSignedIn = account != ""
		l.pandaSessionVerified = l.pandaVerified()
	}
	if following && account == "" {
		l.leaveDiscover()
		return
	}
	if adultOnly && !l.pandaSessionVerified {
		l.discoverErr = l.pandaVerificationHint()
		return
	}
	l.discoverBusy = true
	ctx, cancel := context.WithTimeout(l.session, 18*time.Second)
	if following {
		l.pandaFollowingCancel = cancel
	}

	go func() {
		var rooms []livepkg.SearchRoom
		var more bool
		var err error
		if following {
			rooms, more, err = svc.PandaLiveFollowing(ctx, pandaPage)
		} else if adultOnly {
			rooms, more, err = svc.PandaLiveAdultRooms(ctx, kw, pandaPage)
			rooms = slices.DeleteFunc(rooms, func(r livepkg.SearchRoom) bool {
				return r.Platform != livepkg.PlatformPandaLive || !r.IsAdult
			})
		} else if pandaPage > 0 && kw != "" {
			rooms, more, err = svc.PandaLiveCatalog(ctx, kw, pandaPage)
		} else if pandaPage > 0 {
			rooms, more, err = svc.PandaLiveRooms(ctx, pandaPage)
		} else {
			rooms, err = svc.Search(ctx, kw, plat, off...)
		}
		cancel()
		a.post(func() {
			if a.ml != l || l.discoverGen != gen {
				return
			}
			l.discoverBusy = false
			if err != nil && plat == livepkg.PlatformPandaLive && l.pandaRemote.enabled && !l.pandaRemote.failed {
				a.refreshPandaAccount(l)
			}
			if following {
				l.pandaFollowingCancel = nil
				if current := l.pandaAccount(); current != account {
					if current == "" {
						l.leaveDiscover()
					} else {
						a.liveRefreshPandaRooms()
					}
					return
				}
				if err != nil {
					l.discoverErr = tl("官网关注加载失败，请重试")
					return
				}
			}
			if adultOnly && !l.pandaVerified() {
				l.discoverErr = l.pandaVerificationHint()
				return
			}
			l.discoverResults = rooms
			if following {
				for _, room := range rooms {
					l.bookmarks.set(room.RoomID, true)
				}
			}
			l.discoverHasMore = more
			l.discoverList = ui.ListState{}
			l.pandaGrid = ui.ListState{}

			switch {
			case errors.Is(err, dy.ErrVerify):
				l.discoverNeedVerify = true
				if !a.liveAnonymous && a.win != nil && l.discoverVerifiedKw != kw {
					l.discoverVerifiedKw = kw
					a.verify(dy.SearchLiveVerifyPath(kw), func() {
						a.liveRunSearch(kw)
					})
				}
			case errors.Is(err, dy.ErrNeedLogin):
				l.discoverNeedLogin = true
			case err != nil && len(rooms) == 0:
				l.discoverErr = tl(err.Error())
			}
		})
	}()
}

func (a *app) liveSubscribeSearchRoom(rm livepkg.SearchRoom) {
	l := a.ensureLive()
	if l.follows == nil || !livepkg.IsLivePlatform(rm.Platform) || strings.TrimSpace(rm.RoomID) == "" {
		return
	}
	groups := l.follows.Groups()
	var selectable []string
	for _, g := range groups {
		if g != "全部" {
			selectable = append(selectable, g)
		}
	}
	grp := livepkg.MatchGroup(rm.Category, rm.Title, rm.Anchor, groups)
	if grp == "" {
		grp = livepkg.FallbackGroup(selectable)
	}
	name := firstNonEmptyStr(rm.Anchor, rm.Title, livePlatformLabel(rm.Platform)+" "+rm.RoomID)
	saved, added, err := l.follows.Add(livepkg.Channel{
		Platform: rm.Platform,
		RoomID:   strings.TrimSpace(rm.RoomID),
		Name:     name,
		Group:    grp,
		URL:      livepkg.CanonicalURL(rm.Platform, rm.RoomID),
	})
	if err != nil {
		a.toast = "订阅失败：" + err.Error()
		return
	}
	if l.statuses == nil {
		l.statuses = map[string]livepkg.RoomStatus{}
	}
	l.statuses[l.statusKey(saved)] = livepkg.RoomStatus{
		PandaRoomType:    rm.PandaRoomType,
		PandaReplay:      rm.PandaReplay,
		RealRoomID:       rm.VideoID,
		Platform:         rm.Platform,
		RoomID:           rm.RoomID,
		Title:            rm.Title,
		Anchor:           rm.Anchor,
		Category:         rm.Category,
		Cover:            rm.Cover,
		Avatar:           rm.Avatar,
		IsAdult:          rm.IsAdult,
		PasswordRequired: rm.PasswordRequired,
		State:            rm.State,
		CheckedAt:        a.clockNow(),
	}
	if rm.Platform == livepkg.PlatformPandaLive {
		l.linkPandaChannel(rm.RoomID, saved.ID)
	}
	if added {
		a.toast = "已订阅 " + name
	} else {
		a.toast = "已在订阅列表中"
	}
}

func formatLiveViewerCount(online int64, text string) string {
	if s := strings.TrimSpace(text); s != "" {
		return s
	}
	if online <= 0 {
		return ""
	}
	if online >= 10000 {
		return fmt.Sprintf("%.1f万", float64(online)/10000.0)
	}
	return fmt.Sprintf("%d", online)
}

func (a *app) liveSubmitInput() {
	l := a.ensureLive()
	if l.resolving {
		return
	}
	l.inputBrowserURL = ""
	raw := strings.TrimSpace(l.rawInput)
	if raw == "" {
		if l.platformFilter == livepkg.PlatformPandaLive {
			a.liveLoadDiscover("", 1)
			return
		}
		l.inputHint = "请输入主播/游戏名搜索，或粘贴链接 / 口令"
		return
	}
	// A creator may be offline or outside the current feed. New searches
	// cover all creators. The 19+ tab can filter the results afterwards.
	if l.platformFilter == livepkg.PlatformPandaLive && !livepkg.IsDirectLinkOrCommand(raw) {
		l.pandaAdultOnly = false
		a.liveLoadDiscover(raw, 1)
		return
	}
	fallback := l.inputPlatform
	if fallback == "" {
		fallback = l.platformFilter
	}
	parsed := livepkg.ParseInput(raw, fallback)
	if parsed.OK && parsed.Platform == livepkg.PlatformWeb && livepkg.IsPandaLiveHome(parsed.URL) {
		a.liveFilterPlatform(livepkg.PlatformPandaLive)
		return
	}
	if parsed.OK && livepkg.IsLivePlatform(parsed.Platform) && parsed.Platform != livepkg.PlatformDouyu && parsed.Platform != livepkg.PlatformYouTube {
		a.liveCommitParsedInput(parsed, true)
		return
	}
	if parsed.NeedsPlatform && parsed.RoomID != "" && fallback == "" {
		l.pendingRoomID = parsed.RoomID
		l.inputHint = "点击平台直达房号，或查看下方搜索结果"
		a.liveRunSearch(raw)
		return
	}
	// Plain keywords (not URLs, share short-links, or prefixed room IDs) trigger cross-platform live search!
	if !parsed.OK && !parsed.NeedsShortResolve && !livepkg.IsDirectLinkOrCommand(raw) {
		l.inputHint = ""
		l.pendingRoomID = ""
		a.liveRunSearch(raw)
		return
	}

	svc := l.service()
	if svc == nil {
		if parsed.OK && livepkg.IsLivePlatform(parsed.Platform) {
			a.liveCommitParsedInput(parsed, true)
			return
		}
		l.inputHint = firstNonEmptyStr(parsed.Reason, "直播服务未就绪")
		return
	}

	l.cancelResolve()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	l.resolveCancel = cancel
	l.resolving = true
	gen := l.resolveGen
	l.inputHint = "正在解析直播间链接…"

	go func() {
		resolved, err := svc.ResolveInput(ctx, raw, fallback)
		cancel()
		a.post(func() {
			if a.ml != l || l.resolveGen != gen {
				return
			}
			l.resolving = false
			l.resolveCancel = nil
			if parsed.Platform == livepkg.PlatformYouTube && err != nil {
				l.inputHint = liveYouTubeError(err)
				if errors.Is(err, livepkg.ErrExternalPlayback) {
					l.inputBrowserURL = livepkg.CanonicalURL(parsed.Platform, parsed.RoomID)
				}
				return
			}
			if resolved.OK && livepkg.IsLivePlatform(resolved.Platform) && resolved.RoomID != "" {
				a.liveCommitParsedInput(resolved, true)
				return
			}
			if resolved.NeedsPlatform && resolved.RoomID != "" {
				l.pendingRoomID = resolved.RoomID
				l.inputHint = "纯房号请选择所属直播平台"
				return
			}
			// Fallback to cross-platform keyword search when link parsing finds no room URL.
			l.inputHint = ""
			a.liveRunSearch(raw)
		})
	}()
}

func (a *app) livePickPendingPlatform(p livepkg.Platform) {
	l := a.ensureLive()
	rid := strings.TrimSpace(l.pendingRoomID)
	if rid == "" || !livepkg.IsLivePlatform(p) {
		return
	}
	l.pendingRoomID = ""
	if p == livepkg.PlatformDouyu && l.service() != nil {
		l.rawInput = "douyu:" + rid
		a.liveSubmitInput()
		return
	}
	parsed := livepkg.ParseInput(rid, p)
	if parsed.OK {
		a.liveCommitParsedInput(parsed, true)
	}
}

func (a *app) liveCommitParsedInput(parsed livepkg.ParsedInput, subscribe bool) {
	l := a.ensureLive()
	if !livepkg.IsLivePlatform(parsed.Platform) || strings.TrimSpace(parsed.RoomID) == "" {
		l.inputHint = "暂不支持该链接作为原生直播间打开"
		return
	}
	roomURL := strings.TrimSpace(parsed.URL)
	if roomURL == "" || livepkg.IsDesktopOnly(parsed.Platform) {
		roomURL = livepkg.CanonicalURL(parsed.Platform, parsed.RoomID)
	}

	custom := strings.TrimSpace(l.customName)
	displayName := firstNonEmptyStr(custom, strings.TrimSpace(parsed.SuggestedName), livePlatformLabel(parsed.Platform)+" "+parsed.RoomID)
	var groups []string
	if l.follows != nil {
		groups = l.follows.Groups()
	}
	var selectable []string
	for _, g := range groups {
		if g != "全部" {
			selectable = append(selectable, g)
		}
	}
	fallbackGrp := livepkg.FallbackGroup(selectable)
	isAutoGrp := l.inputGroup == "" || l.inputGroup == liveAutoGroupValue
	chosenGrp := l.inputGroup
	if isAutoGrp {
		chosenGrp = livepkg.MatchGroup(parsed.SuggestedCategory, l.rawInput, displayName, groups)
		if chosenGrp == "" {
			chosenGrp = fallbackGrp
		}
	}

	ch := livepkg.Channel{
		Platform:     parsed.Platform,
		RoomID:       strings.TrimSpace(parsed.RoomID),
		Name:         displayName,
		Group:        chosenGrp,
		URL:          roomURL,
		RemarkLocked: custom != "",
		GroupLocked:  !isAutoGrp,
	}

	if subscribe && l.follows != nil {
		saved, added, err := l.follows.Add(ch)
		if err == nil {
			ch = saved
			l.inputHint = ""
			switch {
			case l.platformOff(ch.Platform):
				a.toast = "这个平台已关闭：直播间照常打开，订阅在开启平台后显示"
			case !added:
				a.toast = "已在关注列表，已为你切入直播间"
			}
		}
	}

	l.rawInput = ""
	l.customName = ""
	l.pendingRoomID = ""

	slotIdx := l.targetPlaySlot()
	if parsed.VideoID != "" {
		a.liveOpenVideoInSlot(slotIdx, liveChanDrag{Platform: ch.Platform, RoomID: ch.RoomID, Name: ch.Name, ChanID: ch.ID, VideoID: parsed.VideoID})
	} else {
		a.livePlayChannelInSlot(slotIdx, ch)
	}
	a.liveEnrichSingleChannel(ch)
}

func (l *liveApp) cancelResolve() {
	l.resolveGen++
	l.resolving = false
	if l.resolveCancel != nil {
		l.resolveCancel()
		l.resolveCancel = nil
	}
}

func (l *liveApp) cancelYTEnrichment() {
	if l.ytEnrichCancel != nil {
		l.ytEnrichCancel()
		l.ytEnrichCtx, l.ytEnrichCancel = nil, nil
	}
}

func (a *app) liveEnrichSingleChannel(ch livepkg.Channel) {
	l := a.ml
	svc := l.service()
	if l == nil || svc == nil || !livepkg.IsLivePlatform(ch.Platform) {
		return
	}
	gen := l.checkGen
	parent := l.session
	if ch.Platform == livepkg.PlatformYouTube {
		if l.ytEnrichCtx == nil {
			l.ytEnrichCtx, l.ytEnrichCancel = context.WithCancel(parent)
		}
		parent = l.ytEnrichCtx
	}
	go func() {
		ctx, cancel := context.WithTimeout(parent, 10*time.Second)
		st, err := svc.CheckStatus(ctx, ch.Platform, ch.RoomID)
		cancel()
		if err != nil {
			return
		}
		a.post(func() {
			if a.ml != l || parent.Err() != nil || (ch.Platform == livepkg.PlatformPandaLive && l.checkGen != gen) {
				return
			}
			if l.statuses == nil {
				l.statuses = map[string]livepkg.RoomStatus{}
			}
			l.statuses[l.statusKey(ch)] = st
			if ch.ID == "" || l.follows == nil {
				return
			}
			groups := l.follows.Groups()
			_, _, _ = l.follows.Update(ch.ID, func(c *livepkg.Channel) {
				if !c.RemarkLocked && strings.TrimSpace(st.Anchor) != "" {
					c.Name = strings.TrimSpace(st.Anchor)
				}
				if !c.GroupLocked {
					if matched := livepkg.MatchGroup(st.Category, st.Title, st.Anchor, groups); matched != "" {
						c.Group = matched
					}
				}
			})
		})
	}()
}

// targetPlaySlot is the cell a room picked in the list or the search opens
// in: the focused one, unless it plays and another on the stage is empty,
// which takes it rather than the stream watched being replaced.
func (l *liveApp) targetPlaySlot() int {
	vis := l.layout.visibleCount()
	if l.focusedSlot < 0 || l.focusedSlot >= vis {
		return 0
	}
	if l.cells[l.focusedSlot].hasRoom() {
		for i := range vis {
			if !l.cells[i].hasRoom() {
				return i
			}
		}
	}
	return l.focusedSlot
}

func (a *app) liveSubscribeCell(slotIdx int) {
	l := a.ensureLive()
	if slotIdx < 0 || slotIdx >= len(l.cells) || l.follows == nil {
		return
	}
	cell := l.cells[slotIdx]
	if !cell.hasRoom() {
		return
	}
	groups := l.follows.Groups()
	var selectable []string
	for _, g := range groups {
		if g != "全部" {
			selectable = append(selectable, g)
		}
	}
	grp := livepkg.MatchGroup(cell.category, cell.title, cell.anchor, groups)
	if grp == "" {
		grp = livepkg.FallbackGroup(selectable)
	}
	name := firstNonEmptyStr(cell.anchor, cell.title, livePlatformLabel(cell.platform)+" "+cell.roomID)
	saved, added, err := l.follows.Add(livepkg.Channel{
		Platform: cell.platform,
		RoomID:   cell.roomID,
		Name:     name,
		Group:    grp,
		URL:      livepkg.CanonicalURL(cell.platform, cell.roomID),
	})
	if err != nil {
		a.toast = "订阅失败：" + err.Error()
		return
	}
	cell.channelID = saved.ID
	if added {
		if cell.platform == livepkg.PlatformPandaLive {
			a.liveEnrichSingleChannel(saved)
		}
		a.toast = "已加入直播订阅"
	} else {
		a.toast = "该主播已在订阅列表中"
	}
}

func (l *liveApp) isChannelSubscribed(p livepkg.Platform, roomID string) (livepkg.Channel, bool) {
	if l == nil || l.follows == nil {
		return livepkg.Channel{}, false
	}
	return l.follows.FindRoom(p, roomID)
}

// --- Group Management & Backup Import/Export ---

var liveBackupFilters = []mygo.FileFilter{{Name: "MyLive 直播订阅备份", Extensions: []string{"json"}}}

func (a *app) liveExportFollowsDialog() {
	l := a.ensureLive()
	if l.follows == nil {
		return
	}
	data, err := l.follows.ExportBackup()
	if err != nil {
		a.toast = "导出失败：" + err.Error()
		return
	}
	win := a.win
	now := a.clockNow()
	go func() {
		dest, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      win,
			Title:       tl("导出直播订阅"),
			DefaultPath: "MyLive-follows-" + now.Format("20060102-1504") + ".json",
			Filters:     liveBackupFilters,
		})
		if err == nil && dest != "" {
			err = os.WriteFile(dest, data, 0o644)
		}
		a.post(func() {
			switch {
			case err != nil:
				a.toast = "导出失败：" + err.Error()
			case dest != "":
				a.toast = "已导出直播订阅备份"
			}
		})
	}()
}

func (a *app) liveImportFollowsDialog() {
	l := a.ensureLive()
	if l.follows == nil {
		return
	}
	win := a.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:  win,
			Title:   tl("导入直播订阅"),
			Filters: liveBackupFilters,
		})
		var data []byte
		if err == nil && len(paths) > 0 {
			data, err = os.ReadFile(paths[0])
		}
		a.post(func() {
			if err != nil {
				a.toast = "导入失败：" + err.Error()
				return
			}
			if len(data) == 0 {
				return
			}
			res, ierr := l.follows.ImportBackup(data)
			if ierr != nil {
				a.toast = "导入失败：" + ierr.Error()
				return
			}
			a.toast = fmt.Sprintf("已导入 %d 个直播间（跳过重复 %d 个）", res.Added, res.Skipped)
			a.liveRefreshStatuses()
		})
	}()
}

// --- Subscription Sidebar UI ---

func liveStateRank(st livepkg.LiveState) int {
	switch st {
	case livepkg.StateLive:
		return 0
	case livepkg.StateReplay:
		return 1
	case livepkg.StateUnknown, "":
		return 2
	default:
		return 3
	}
}

// filterKeyword is what the words typed in the sidebar narrow the
// subscriptions to.
func (l *liveApp) filterKeyword() string {
	q := strings.TrimSpace(l.searchQuery)
	if q == "" && !l.discoverOpen && !livepkg.IsDirectLinkOrCommand(l.rawInput) {
		q = strings.TrimSpace(l.rawInput)
	}
	return q
}

func (l *liveApp) filteredChannels() []livepkg.Channel {
	return l.channelSelection(false)
}

// Counts and rows share the same platform, group and query. Only the list
// applies the live-only toggle and sorting.
func (l *liveApp) channelSelection(countOnly bool) []livepkg.Channel {
	if l == nil || l.follows == nil {
		return nil
	}
	all := append(l.follows.List(), l.accountChannels()...)
	if !countOnly && !l.sortCustom {
		slices.SortStableFunc(all, func(a, b livepkg.Channel) int {
			if a.Pinned != b.Pinned {
				if a.Pinned {
					return -1
				}
				return 1
			}
			stA, _ := l.roomStatus(a)
			stB, _ := l.roomStatus(b)
			rA, rB := liveStateRank(stA.State), liveStateRank(stB.State)
			if rA != rB {
				return rA - rB
			}
			return 0
		})
	}

	q := strings.ToLower(l.filterKeyword())
	out := make([]livepkg.Channel, 0, len(all))
	for _, ch := range all {
		if !livepkg.IsLivePlatform(ch.Platform) || l.platformOff(ch.Platform) {
			continue
		}
		if l.platformFilter == livepkg.PlatformPandaLive && ch.FromAccount || l.platformFilter != "" && ch.Platform != l.platformFilter {
			continue
		}
		st, _ := l.roomStatus(ch)
		if !countOnly && l.platformFilter != livepkg.PlatformPandaLive && l.onlyLive && st.State != livepkg.StateLive && st.State != livepkg.StateReplay {
			continue
		}
		if q != "" {
			match := strings.Contains(strings.ToLower(ch.Name), q) ||
				strings.Contains(strings.ToLower(ch.RoomID), q) ||
				strings.Contains(strings.ToLower(livePlatformLabel(ch.Platform)), q) ||
				strings.Contains(strings.ToLower(st.Title), q) ||
				strings.Contains(strings.ToLower(st.Anchor), q)
			if !match {
				continue
			}
		}
		out = append(out, ch)
	}
	return out
}

func (l *liveApp) liveCounts() (liveNow, total int) {
	if l == nil || l.follows == nil {
		return 0, 0
	}
	for _, ch := range l.channelSelection(true) {
		total++
		if st, ok := l.roomStatus(ch); ok && (st.State == livepkg.StateLive || st.State == livepkg.StateReplay) {
			liveNow++
		}
	}
	return liveNow, total
}

func (l *liveApp) isChannelPlaying(ch livepkg.Channel) bool {
	room := l.findOpenRoom(ch.Platform, ch.RoomID)
	return room != nil && !room.needsRoomRetry()
}

func (a *app) liveSidebar(c *ui.Context, l *liveApp) {
	ui.Column(c.Key("live-sidebar")).Width(288).Shrink(0).Background(pal.raised).Children(func() {
		// 1. Single Unified Live Search / Subscription Filter / Paste Link Bar
		ui.Column(c.Key("live-add-sec")).Padding(10, 10, 8, 10).Gap(6).Children(func() {
			focused := c.Focused(l.inputBox)
			isLink := livepkg.IsDirectLinkOrCommand(l.rawInput)
			ui.Row(c.Key("live-smart-bar")).Height(34).Padding(0, 4, 0, 10).Gap(6).Radius(8).AlignItems(ui.Center).
				Background(onOff(focused, pal.searchFocus, pal.searchTint)).
				Border(1, onOff(focused, pal.focusBorder, pal.searchBorder)).Children(func() {
				ui.Icon(c, onOff(isLink, iconLink, iconSearch)).Size(13, 13).TextColor(pal.faint)
				in := ui.TextInputBase(c.Key("live-smart-input"), &l.rawInput).Bind(&l.inputBox).Grow(1).MinWidth(0).
					Placeholder(tl(onOff(l.platformFilter == livepkg.PlatformPandaLive, "搜主播 ID / 昵称 / 标题", "搜全网直播 / 筛订阅 / 粘贴链接"))).FontSize(12).Label(tl("智能直播间输入框"))
				if l.focusSearch {
					in.Focus()
					l.focusSearch = false
				}
				if in.Changed() {
					l.cancelResolve()
					l.pendingRoomID = ""
					l.inputHint = ""
					l.inputBrowserURL = ""
					if strings.TrimSpace(l.rawInput) == "" {
						a.liveClearSearch()
					}
				}
				if in.Submitted() {
					a.liveSubmitInput()
				}
				if l.rawInput != "" {
					if iconButton(c.Key("live-smart-clear"), iconClose, 11, pal.muted, "清空输入").Clicked() {
						a.liveClearSearch()
					}
				}

				busy := l.resolving || l.discoverBusy
				goBtn := ui.ButtonBase(c.Key("live-smart-submit")).Height(26).PaddingX(8).Radius(6).Center().
					FocusRing(false).Disabled(busy).Label(tl(onOff(!isLink && l.platformFilter == livepkg.PlatformPandaLive, "搜索主播", "添加并观看"))).
					Tooltip(tl(onOff(isLink, "解析并打开直播间", onOff(l.platformFilter == livepkg.PlatformPandaLive, "搜索所有主播，含未开播", "搜索全平台直播或打开链接")))).
					Background(onOff(busy, pal.accent.Alpha(0.5), pal.accent))
				goBtn.Children(func() {
					if l.platformFilter == livepkg.PlatformPandaLive && !isLink && !busy {
						ui.Text(c, tl("搜索")).FontSize(11.5).FontWeight(boldWeight(600)).TextColor(white).SingleLine()
					} else {
						ui.Icon(c, onOff(busy, iconRefresh, onOff(isLink, iconPlus, iconSearch))).Size(13, 13).TextColor(white)
					}
				})
				if goBtn.Clicked() {
					a.liveSubmitInput()
				}
			})

			if l.pendingRoomID != "" {
				ui.Row(c.Key("live-pending-plat")).Gap(4).AlignItems(ui.Center).Wrap().Children(func() {
					ui.Text(c, tl("选择平台：")).FontSize(11.5).TextColor(pal.muted)
					for _, plat := range livePlatforms {
						if l.platformOff(plat) {
							continue
						}
						liveFilterChip(c, "pick-plat:"+string(plat), plat, livePlatformLabel(plat), false, livePlatformColor(plat), func() {
							a.livePickPendingPlatform(plat)
						})
					}
				})
			}

			if l.inputHint != "" {
				ui.Text(c, tl(l.inputHint)).FontSize(11.5).TextColor(pal.accent).MaxLines(2)
			}
			if l.inputBrowserURL != "" {
				ui.Row(c).Gap(6).Wrap().Children(func() {
					if ui.Button(c.Key("live-input-retry"), tl("重新解析")).Clicked() {
						a.liveSubmitInput()
					}
					if ui.Button(c.Key("live-input-browser"), tl("在浏览器中观看")).Clicked() {
						if err := openExternalBrowser(l.inputBrowserURL); err != nil {
							a.toast = "无法打开浏览器"
						}
					}
				})
			}
		})

		ui.Box(c).Height(1).Background(pal.hairline)

		// 2. Platform filters and a separate navigation row for PandaLive.
		ui.Column(c.Key("live-filter-sec")).Padding(8, 10).Gap(7).Children(func() {
			if !l.discoverOpen && l.platformFilter != livepkg.PlatformPandaLive {
				a.liveListTabs(c, l)
			}
			a.livePlatformTabs(c, l)
			if l.platformFilter == livepkg.PlatformPandaLive {
				ui.Row(c.Key("live-panda-nav")).Height(32).Padding(3).Gap(2).Radius(9).Background(liveRailSurface()).AlignItems(ui.Center).Children(func() {
					livePandaTab(c, "live-panda-rec", "推荐", l.discoverOpen && !l.pandaFollowing && !l.pandaAdultOnly, func() { a.livePandaBrowse(false) })
					livePandaTab(c, "live-panda-adult", "仅看19+", l.discoverOpen && !l.pandaFollowing && l.pandaAdultOnly, func() { a.livePandaBrowse(true) })
					livePandaTab(c, "live-panda-follows", "我的关注", l.pandaFollowsOpen(), func() { a.liveOpenPandaFollows(l) })
				})
			}

			if l.pandaFollowsOpen() {
				a.livePandaFollowingBar(c, l)
				return
			}
			if l.discoverOpen {
				ui.Row(c.Key("live-discover-bar")).Height(26).AlignItems(ui.Center).Gap(6).Children(func() {
					if l.discoverKeyword != "" {
						ui.Icon(c, iconSearch).Size(12, 12).TextColor(pal.accent)
						rawText(c, l.discoverKeyword).FontSize(12).FontWeight(boldWeight(600)).TextColor(pal.strong).SingleLine().Grow(1).Shrink(1).MinWidth(0)
					} else {
						ui.Text(c, tl(onOff(l.pandaAdultOnly, "19+ 直播", "推荐直播"))).FontSize(12).FontWeight(boldWeight(600)).TextColor(pal.strong).SingleLine().Grow(1).Shrink(1).MinWidth(0)
					}
					if l.platformFilter == livepkg.PlatformPandaLive {
						a.livePandaPager(c, l)
						return
					}
					back := "返回订阅"
					switch l.shelf {
					case liveDockHot:
						back = "返回热门"
					case liveDockHistory:
						back = "返回历史"
					}
					backBtn := ui.ButtonBase(c.Key("live-discover-close")).Row().Height(24).PaddingX(8).Gap(4).Radius(6).
						AlignItems(ui.Center).FocusRing(false).Background(pal.pillBg).Border(1, pal.pillBorder).
						Label(tl(back))
					if backBtn.Hovered() {
						backBtn.Background(pal.pillHoverBg)
					}
					backBtn.Children(func() {
						ui.Text(c, tl(back)).FontSize(11.5).TextColor(pal.text).SingleLine()
					})
					if backBtn.Clicked() {
						l.leaveDiscover()
					}
				})
				return
			}
			if l.shelf == liveDockHistory {
				a.liveHistoryBar(c, l)
				return
			}
			if l.shelf == liveDockHot {
				ui.Row(c.Key("live-hot-bar")).Height(24).AlignItems(ui.Center).Children(func() {
					ui.Text(c, tl("各平台正在热播，点击即看")).FontSize(11.5).TextColor(pal.muted).SingleLine().Grow(1).Shrink(1).MinWidth(0)
					if iconButton(c.Key("live-hot-refresh"), iconRefresh, 12, pal.muted, "刷新热门直播").Clicked() {
						a.liveReloadHot(l)
					}
				})
				return
			}

			a.liveGroupBar(c, l)

			a.liveListControls(c, l)
		})

		ui.Box(c).Height(1).Background(pal.hairline)

		// 3. Scrollable Shelf: Live Cross-Platform Search Results OR Followed Channels
		if l.allPlatformsOff() {
			a.liveAllPlatformsOff(c, "live-side")
		} else if l.discoverOpen {
			a.liveDiscoverShelf(c, l)
		} else if l.pandaFollowsOpen() {
			a.liveGroupedChannels(c, l)
		} else if l.shelf == liveDockHot {
			a.liveHotShelf(c, l)
		} else if l.shelf == liveDockHistory {
			a.liveHistoryShelf(c, l)
		} else {
			a.liveAccountNotices(c, l)
			a.liveGroupedChannels(c, l)
		}

		ui.Box(c).Height(1).Background(pal.hairline)

		// Only subscription tools belong here. Account and window actions live in the top bar.
		ui.Row(c.Key("live-sidebar-foot")).Height(38).PaddingX(10).Gap(6).AlignItems(ui.Center).Children(func() {
			if liveFooterButton(c, "live-import-btn", "导入订阅") {
				a.liveImportFollowsDialog()
			}
			ui.Box(c).Width(1).Height(14).Background(pal.hairline)
			if liveFooterButton(c, "live-export-btn", "导出订阅") {
				a.liveExportFollowsDialog()
			}
		})
	})
}

// liveAnchorFace is a streamer's round avatar with the platform in its corner,
// or the platform's logo until the avatar is known; the dot says on air.
func liveAnchorFace(c *ui.Context, l *liveApp, p livepkg.Platform, avatar string, size float32, bright, onAir bool) {
	opacity := onOff(bright, float32(1), 0.55)
	ui.Box(c).Size(size, size).Shrink(0).Tooltip(tl(livePlatformLabel(p))).Children(func() {
		var face *ui.Bitmap
		if avatar != "" && l.img != nil {
			face = l.img.getSized(avatar, avatarEdge)
		}
		if face != nil {
			ui.Image(c, face).Size(size, size).Radius(size / 2).Fit(ui.Cover).Opacity(opacity)
			livePlatformBadge(c, p, 14).Absolute().Left(-2).Bottom(-2)
		} else {
			ui.Image(c, livePlatformLogo(p)).Size(size, size).Radius(size / 2).Fit(ui.Cover).Opacity(opacity)
		}
		if onAir {
			ui.Box(c).Absolute().Right(-1).Bottom(-1).Size(10, 10).Radius(5).
				Background(ui.Hex("#10b981")).Border(2, pal.raised)
		}
	})
}

func (a *app) liveDiscoverDouyinNotice(c *ui.Context, l *liveApp) {
	if !l.discoverNeedVerify && !l.discoverNeedLogin {
		return
	}
	ui.Row(c.Key("live-disc-dy-notice")).Margin(6, 8, 0, 8).Padding(7, 9).Gap(7).Radius(8).
		AlignItems(ui.Center).Background(pal.bg.Alpha(0.55)).Border(1, pal.cardBorder).Children(func() {
		livePlatformBadge(c, livepkg.PlatformDouyin, 18)
		if a.liveAnonymous {
			ui.Text(c, tl("匿名观看时无法完成抖音登录或验证")).FontSize(11.5).TextColor(pal.muted)
			return
		}
		msg := onOff(l.discoverNeedVerify, "抖音搜索需完成安全验证", "登录抖音账号后可搜索抖音直播间")
		ui.Text(c, tl(msg)).FontSize(11.5).TextColor(pal.muted).Grow(1).Shrink(1).MinWidth(0)
		actLbl := onOff(l.discoverNeedVerify, "立即验证", "扫码登录")
		actBtn := ui.ButtonBase(c.Key("live-disc-dy-act")).Height(24).PaddingX(8).Radius(6).Center().
			Shrink(0).FocusRing(false).Background(pal.accent.Alpha(0.18)).Border(1, pal.accent.Alpha(0.5)).
			Label(tl(actLbl))
		actBtn.Children(func() {
			ui.Text(c, tl(actLbl)).FontSize(11).FontWeight(boldWeight(600)).TextColor(pal.accent).SingleLine()
		})
		if actBtn.Clicked() {
			kw := l.discoverKeyword
			if l.discoverNeedVerify {
				a.verify(dy.SearchLiveVerifyPath(kw), func() {
					a.liveRunSearch(kw)
				})
			} else {
				a.liveOpenAuthDialog(livepkg.PlatformDouyin)
			}
		}
	})
}

func (a *app) liveDiscoverShelf(c *ui.Context, l *liveApp) {
	if l.pandaFollowing && (l.discoverBusy || len(l.discoverResults) == 0) {
		a.livePandaFollowingEmpty(c, l)
		return
	}
	if l.discoverBusy {
		ui.Column(c.Key("live-disc-loading")).Grow(1).Center().Padding(20).Gap(8).Children(func() {
			msg := onOff(l.discoverKeyword == "", "正在加载直播…", "正在搜索直播间")
			ui.Spinner(c).Size(22, 22).TextColor(pal.accent).Label(tl(msg))
			ui.Text(c, tl(msg)).FontSize(12).TextColor(pal.muted)
		})
		return
	}
	a.liveDiscoverDouyinNotice(c, l)
	if len(l.discoverResults) == 0 {
		ui.Column(c.Key("live-disc-empty")).Grow(1).Center().Padding(20).Gap(6).Children(func() {
			verifyAge := l.platformFilter == livepkg.PlatformPandaLive && l.pandaAdultOnly && !l.pandaVerified()
			ui.Text(c, tl(onOff(verifyAge, "需要年龄验证", "未找到相关直播间"))).FontSize(13.5).FontWeight(boldWeight(600)).TextColor(pal.muted)
			msg := tl(onOff(l.discoverPandaPage > 0, "本页暂无直播，可翻页或刷新列表", "尝试换个关键词，或切换上方平台筛选"))
			if l.discoverErr != "" {
				msg = l.discoverErr
			}
			rawText(c, msg).FontSize(12).TextColor(pal.muted).TextAlign(ui.Center).MaxLines(4)
		})
		return
	}

	items := l.discoverResults
	l.discoverList.KeepOffset = true
	l.discoverList.Key = func(row int) any {
		if row >= 0 && row < len(items) {
			return liveSearchKey(items[row])
		}
		return row
	}
	ui.List(c.Key("live-disc-list"), &l.discoverList, len(items), func(row int) {
		a.liveDiscoverRow(c, l, items[row])
	}).Grow(1).Padding(6, 8)
}

func (a *app) liveRoomTabOpener(l *liveApp, room liveChanDrag, kind livepkg.PandaRoomType, password, locked bool) func(bool) {
	return func(bg bool) {
		if a.livePandaGate(l, kind, password) {
			return
		}
		if room.Platform == livepkg.PlatformPandaLive && locked {
			a.liveOpenAuthDialog(room.Platform)
			return
		}
		a.browserOpenLiveRoomTab(room, bg)
	}
}

func (a *app) liveRoomMenu(room liveChanDrag, openInTab func(bool)) func(*ui.Menu) {
	return func(m *ui.Menu) {
		if a.browser.on && livepkg.IsLivePlatform(room.Platform) && strings.TrimSpace(room.RoomID) != "" {
			a.browserAddTabMenuItems(m, openInTab)
			m.Separator()
		}
		if m.Item(tl("独立窗口打开")).Chosen() {
			a.liveOpenVideoInWindow(room)
		}
	}
}

func (a *app) liveDiscoverRow(c *ui.Context, l *liveApp, rm livepkg.SearchRoom) {
	isLive := rm.State == livepkg.StateLive || rm.State == livepkg.StateReplay
	subChan, subbed := l.isChannelSubscribed(rm.Platform, rm.RoomID)
	key := "disc:" + liveSearchKey(rm)

	dragPayload := liveChanDrag{
		Platform: rm.Platform,
		RoomID:   rm.RoomID,
		VideoID:  rm.VideoID,
		Name:     firstNonEmptyStr(rm.Anchor, rm.Title),
		Title:    rm.Title,
		Cover:    rm.Cover,
		ChanID:   subChan.ID,
	}

	row, room := l.liveRailBroadcastRow(c, key, dragPayload)
	playing := room != nil
	tags := railTags(room, rm.PandaRoomType, rm.PasswordRequired, rm.Platform == livepkg.PlatformPandaLive && rm.State == livepkg.StateLive && !rm.Locked, rm.PandaReplay, rm.Title)
	open := func() {
		if a.livePandaGate(l, rm.PandaRoomType, rm.PasswordRequired) {
			return
		}
		if rm.Platform == livepkg.PlatformPandaLive && rm.Locked {
			a.liveOpenAuthDialog(rm.Platform)
			return
		}
		a.liveSelectBroadcast(l.targetPlaySlot(), dragPayload)
	}
	l.liveRailContent(c, row, room, tags, open, func() {
		openInTab := a.liveRoomTabOpener(l, dragPayload, rm.PandaRoomType, rm.PasswordRequired, rm.Locked)
		openBtn := ui.ButtonBase(c.Key(key + ":open")).Row().Grow(1).MinWidth(0).Height(48).Gap(9).
			AlignItems(ui.Center).Justify(ui.Start).FocusRing(false).
			Label(rawStr(firstNonEmptyStr(rm.Anchor, rm.Title))).
			Tooltip(tl(onOff(playing, "切回正在观看的直播间", "点击观看，或直接拖入右侧画面分区"))).
			Drag(dragPayload).ContextMenu(a.liveRoomMenu(dragPayload, openInTab))
		a.browserCardInput(openBtn, openInTab)
		openBtn.Children(func() {
			if l.shelf == liveDockHot && !l.discoverOpen {
				liveRoomThumb(c, l, rm)
			} else if rm.Platform == livepkg.PlatformPandaLive && !rm.Locked {
				a.pandaAvatarLink(c, l, key, rm.RoomID, rm.Avatar, rm.Cover, 33)
			} else if rm.Platform == livepkg.PlatformPandaLive {
				l.pandaAvatar(c, rm.Avatar, rm.Cover, 33)
			} else {
				liveAnchorFace(c, l, rm.Platform, rm.Avatar, 34, isLive, isLive)
			}

			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
					a.pandaNameLink(c, l, key, rm.RoomID, firstNonEmptyStr(rm.Anchor, rm.Title), rm.Platform == livepkg.PlatformPandaLive && !rm.Locked, onOff(playing, liveRailInk(), onOff(isLive, pal.strong, pal.muted)))
					if rm.IsAdult {
						liveRailAge(c)
					}
					if rm.Platform == livepkg.PlatformPandaLive && rm.Locked {
						ui.Text(c, tl("需要年龄验证")).FontSize(10.5).TextColor(pal.muted).SingleLine()
					} else if l.pandaFollowing && isLive && !tags.recorded && !tags.possible {
						ui.Text(c, tl("直播中")).FontSize(11).TextColor(liveRailInk()).SingleLine()
					} else if heat := formatLiveViewerCount(rm.Online, rm.OnlineText); heat != "" && isLive {
						ui.Row(c).Gap(3).MinWidth(39).AlignItems(ui.Center).Justify(ui.End).Shrink(0).Children(func() {
							ink := onOff(playing, liveRailInk(), pal.muted)
							ui.Icon(c, iconEye).Size(11, 11).TextColor(ink)
							rawText(c, heat).FontSize(11).FontWeight(550).FontFeatures("tnum").TextColor(ink).MaxWidth(50).SingleLine()
						})
					} else if !isLive {
						ui.Text(c, tl("未开播")).FontSize(10.5).TextColor(pal.faint).SingleLine()
					}
				})
				meta := liveRailMeta(rm)
				if rm.Platform == livepkg.PlatformPandaLive && l.discoverKeyword != "" && rm.Title != "" && !rm.Locked {
					meta = "#" + rm.RoomID + " · " + meta
				}
				ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
					if !tags.visible() {
						l.liveRailStatus(c, room, false)
					}
					rawText(c, meta).FontSize(11.5).TextColor(onOff(playing, liveRailInk(), pal.muted)).SingleLine().Grow(1).Shrink(1).MinWidth(0)
				})
			})
		})
		if openBtn.Clicked() && l.profile == nil && !a.browserHandleCardClick(openBtn, openInTab) {
			open()
		}

		if rm.Platform == livepkg.PlatformPandaLive {
			a.pandaSaveButton(c, l, key, rm, subChan.ID, row)
			return
		}
		a.liveSubscribeButton(c, key, rm, subbed)
	})
}

func (a *app) liveSubscribeButton(c *ui.Context, key string, rm livepkg.SearchRoom, subbed bool) {
	subBtn := ui.ButtonBase(c.Key(key+":sub")).Size(26, 26).Radius(7).Center().Shrink(0).
		FocusRing(false).
		Background(onOff(subbed, pal.accent.Alpha(0.16), pal.pillBg)).
		Border(1, onOff(subbed, pal.accent.Alpha(0.45), pal.pillBorder)).
		Label(tl(onOff(subbed, "已订阅", "订阅主播"))).
		Tooltip(tl(onOff(subbed, "已在订阅列表", "加入订阅列表")))
	if !subbed && subBtn.Hovered() {
		subBtn.Background(pal.pillHoverBg)
	}
	subBtn.Children(func() {
		ui.Icon(c, onOff(subbed, iconLiveCheck, iconPlus)).Size(12, 12).
			TextColor(onOff(subbed, pal.accent, pal.text))
	})
	if subBtn.Clicked() && !subbed {
		a.liveSubscribeSearchRoom(rm)
	}
}

func (a *app) liveChannelRow(c *ui.Context, l *liveApp, ch livepkg.Channel) {
	st, _ := l.roomStatus(ch)
	isLive := st.State == livepkg.StateLive
	isReplay := st.State == livepkg.StateReplay
	onAirFor := ""
	if isLive {
		onAirFor = liveOnAirFor(st.StartedAt, a.clockNow())
	}

	if l.editingChanID == ch.ID {
		ui.Column(c.Key("chan-edit:"+ch.ID)).Margin(2, 0).Padding(8, 10).Gap(7).Radius(9).
			Background(pal.popover).Border(1, pal.cardBorder).Children(func() {
			ui.Row(c).Height(28).Gap(8).AlignItems(ui.Center).Children(func() {
				if ch.Platform == livepkg.PlatformPandaLive {
					l.pandaAvatar(c, st.Avatar, st.Cover, 22)
				} else {
					livePlatformBadge(c, ch.Platform, 22)
				}
				inFocused := c.Focused(l.editingChanBox)
				ui.Row(c).Grow(1).MinWidth(0).Height(28).PaddingX(8).Radius(6).AlignItems(ui.Center).
					Background(onOff(inFocused, pal.searchFocus, pal.searchTint)).
					Border(1, onOff(inFocused, pal.focusBorder, pal.searchBorder)).Children(func() {
					in := ui.TextInputBase(c.Key("chan-edit-in:"+ch.ID), &l.editingChanName).Bind(&l.editingChanBox).
						Grow(1).MinWidth(0).Placeholder(tl("主播备注名")).FontSize(12).Label(tl("编辑主播备注"))
					if in.Submitted() {
						a.liveSaveChannelEdit(l, ch.ID)
					}
				})
			})
			ui.Row(c).Height(26).Gap(5).AlignItems(ui.Center).Children(func() {
				var grps []string
				for _, g := range l.follows.Groups() {
					if g != "全部" {
						grps = append(grps, g)
					}
				}
				if len(grps) > 0 {
					liveGroupPicker(c.Key("chan-edit-grp:"+ch.ID), &l.editingChanGroup, grps).Width(104).Shrink(1).MinWidth(0).Height(26).FontSize(11.5)
				}
				ui.Spacer(c)

				cancelBtn := ui.ButtonBase(c.Key("chan-edit-cancel:"+ch.ID)).Height(26).PaddingX(10).Radius(6).Center().
					Shrink(0).FocusRing(false).Background(pal.pillBg).Border(1, pal.pillBorder).Label(tl("取消"))
				if cancelBtn.Hovered() {
					cancelBtn.Background(pal.pillHoverBg)
				}
				cancelBtn.Children(func() {
					ui.Text(c, tl("取消")).FontSize(11.5).TextColor(pal.text).SingleLine()
				})
				if cancelBtn.Clicked() {
					l.editingChanID = ""
				}

				saveBtn := ui.ButtonBase(c.Key("chan-edit-save:" + ch.ID)).Height(26).PaddingX(11).Radius(6).Center().
					Shrink(0).FocusRing(false).Background(pal.accent).Label(tl("保存"))
				saveBtn.Children(func() {
					ui.Text(c, tl("保存")).FontSize(11.5).FontWeight(boldWeight(600)).TextColor(white).SingleLine()
				})
				if saveBtn.Clicked() {
					a.liveSaveChannelEdit(l, ch.ID)
				}
			})
		})
		return
	}

	dragPayload := l.channelDrag(ch)

	wrap, room := l.liveRailRow(c, "chan-card:"+ch.ID, ch.Platform, ch.RoomID)
	playing := room != nil
	hovered := wrap.Hovered()
	tags := railTags(room, st.PandaRoomType, st.PasswordRequired, ch.Platform == livepkg.PlatformPandaLive && isLive, st.PandaReplay, st.Title)
	open := func() {
		if !a.livePandaGate(l, st.PandaRoomType, st.PasswordRequired) {
			a.livePlayChannelInSlot(l.targetPlaySlot(), ch)
		}
	}
	l.liveRailContent(c, wrap, room, tags, open, func() {
		openInTab := a.liveRoomTabOpener(l, dragPayload, st.PandaRoomType, st.PasswordRequired, false)
		tip := tl(onOff(playing, "切回正在观看的直播间", "点击切换，或拖动到右侧画面自动分屏"))
		if onAirFor != "" {
			tip = tl(st.StartedAt.Local().Format("2006-01-02 15:04")+" 开播") + "\n" + tip
		}
		mainBtn := ui.ButtonBase(c.Key("chan-open:" + ch.ID)).Row().Grow(1).MinWidth(0).Height(48).Gap(9).
			AlignItems(ui.Center).Justify(ui.Start).FocusRing(false).
			Label(rawStr(ch.Name)).
			Tooltip(rawStr(tip)).
			Drag(dragPayload).ContextMenu(a.liveRoomMenu(dragPayload, openInTab))
		a.browserCardInput(mainBtn, openInTab)
		mainBtn.Children(func() {
			if ch.Platform == livepkg.PlatformPandaLive {
				ui.Box(c).Size(32, 32).Shrink(0).Children(func() {
					a.pandaAvatarLink(c, l, "channel:"+ch.ID, ch.RoomID, st.Avatar, st.Cover, 32)
					if l.platformFilter == "" && (st.Avatar != "" || st.Cover != "") {
						ui.Box(c).Absolute().Right(-2).Bottom(-1).Size(15, 15).Radius(5).Center().Background(pal.raised).Children(func() { livePlatformBadge(c, ch.Platform, 12) })
					}
				})
			} else {
				liveAnchorFace(c, l, ch.Platform, st.Avatar, 36, st.State != livepkg.StateOffline || playing, isLive)
			}

			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
					if ch.Pinned {
						ui.Icon(c, iconPinFilled).Size(10, 10).TextColor(pal.accent)
					}
					a.pandaNameLink(c, l, "channel:"+ch.ID, ch.RoomID, ch.Name, ch.Platform == livepkg.PlatformPandaLive, onOff(playing, liveRailInk(), onOff(st.State == livepkg.StateOffline, pal.muted, pal.strong)))
					if ch.Platform == livepkg.PlatformPandaLive && st.IsAdult {
						liveRailAge(c)
					}
				})
				sub := strings.TrimSpace(st.Title)
				if sub == "" {
					sub = "#" + ch.RoomID
				}
				ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
					if !tags.visible() {
						l.liveRailStatus(c, room, false)
					}
					if ch.FromAccount && !playing && !tags.visible() {
						ui.Text(c, tl("账号关注")).FontSize(10.5).FontWeight(boldWeight(600)).TextColor(liveRailInk()).SingleLine().Shrink(0)
						ui.Text(c, "·").FontSize(10.5).TextColor(pal.faint)
					}
					rawText(c, sub).FontSize(11.5).TextColor(onOff(playing, liveRailInk(), pal.muted)).SingleLine().Grow(1).Shrink(1).MinWidth(0)
				})
			})
		})
		if mainBtn.Clicked() && l.profile == nil && !a.browserHandleCardClick(mainBtn, openInTab) {
			open()
		}

		panda := ch.Platform == livepkg.PlatformPandaLive
		if hovered && ch.FromAccount && !panda {
			liveIconActionBtn(c, "chan-sub:"+ch.ID, iconPlus, "订阅到本地列表", false, func() {
				a.liveSubscribeSearchRoom(livepkg.SearchRoom{Platform: ch.Platform, RoomID: ch.RoomID,
					PandaRoomType: st.PandaRoomType, PasswordRequired: st.PasswordRequired,
					Title: st.Title, Anchor: st.Anchor, Category: st.Category, Cover: st.Cover, Avatar: st.Avatar, State: st.State, IsAdult: st.IsAdult})
			})
		} else if hovered && !ch.FromAccount {
			ui.Row(c.Key("chan-acts:" + ch.ID)).Gap(2).Shrink(0).AlignItems(ui.Center).Children(func() {
				pinLbl := onOff(ch.Pinned, "取消置顶", "置顶")
				if liveIconActionBtn(c, "chan-pin:"+ch.ID, onOff(ch.Pinned, iconPinFilled, iconPin), pinLbl, ch.Pinned, func() {
					_, _, _ = l.follows.Update(ch.ID, func(x *livepkg.Channel) { x.Pinned = !x.Pinned })
				}) {
					return
				}
				if liveIconActionBtn(c, "chan-ren:"+ch.ID, iconLiveEdit, "编辑", false, func() {
					l.editingChanID = ch.ID
					l.editingChanName = ch.Name
					l.editingChanGroup = firstNonEmptyStr(ch.Group, livepkg.FallbackGroup(l.follows.Groups()))
				}) {
					return
				}
				if panda {
					return // Removing a local subscription is in the save menu.
				}
				a.liveConfirmBtn(c, l, "chan-del:"+ch.ID, iconLiveTrash, 24, "删除", func() {
					_, _ = l.follows.Remove(ch.ID)
				})
			})
		} else if !playing || onAirFor != "" { // the title's line says 播放中
			switch {
			case tags.recorded || tags.possible:
				// The replay badge is already shown next to the room title.
			case onAirFor != "": // about as wide as 未开播, for the name to keep its room
				ui.Column(c.Key("chan-since:" + ch.ID)).Shrink(0).Gap(2).AlignItems(ui.End).Children(func() {
					ui.Text(c, tl("已播")).FontSize(10.5).TextColor(pal.faint).SingleLine()
					rawText(c, onAirFor).FontSize(10.5).FontWeight(boldWeight(600)).FontFeatures(digitFeatures(c)).TextColor(ui.Hex("#10b981")).SingleLine()
				})
			case isLive:
				if panda { // the others' avatars have a dot
					ui.Text(c, tl("直播中")).FontSize(11).FontWeight(550).TextColor(liveRailInk()).SingleLine().Shrink(0)
				}
			case isReplay:
				ui.Text(c, tl("轮播")).FontSize(10.5).FontWeight(500).TextColor(ui.Hex("#f59e0b")).SingleLine().Shrink(0)
			case st.State == livepkg.StateOffline:
				ui.Text(c, tl("未开播")).FontSize(10.5).TextColor(pal.faint).SingleLine().Shrink(0)
			}
		}
		if panda {
			a.pandaSaveButton(c, l, "channel:"+ch.ID, livepkg.SearchRoom{
				Platform: ch.Platform, RoomID: ch.RoomID, Title: st.Title, Anchor: firstNonEmptyStr(st.Anchor, ch.Name),
				PandaRoomType: st.PandaRoomType, PasswordRequired: st.PasswordRequired, PandaReplay: st.PandaReplay,
				Category: st.Category, Cover: st.Cover, Avatar: st.Avatar, State: st.State, IsAdult: st.IsAdult,
			}, onOff(ch.FromAccount, "", ch.ID), wrap)
		}
	})
}

func (a *app) liveSaveChannelEdit(l *liveApp, id string) {
	name := strings.TrimSpace(l.editingChanName)
	grp := strings.TrimSpace(l.editingChanGroup)
	if name != "" && l.follows != nil {
		_, _, _ = l.follows.Update(id, func(c *livepkg.Channel) {
			c.Name = name
			c.RemarkLocked = true
			if grp != "" {
				c.Group = grp
				c.GroupLocked = true
			}
		})
	}
	l.editingChanID = ""
}

func liveFilterChip(c *ui.Context, key string, platform livepkg.Platform, label string, active bool, accent ui.Color, onClick func()) {
	title := tl(label)
	if strings.HasPrefix(key, "grp-sel:") {
		title = liveGroupTitle(label)
	}
	b := ui.ButtonBase(c.Key(key)).Row().Height(22).PaddingX(5.5).Gap(3.5).Radius(11).AlignItems(ui.Center).FocusRing(false).Label(rawStr(title))
	rail := strings.HasPrefix(key, "grp-sel:") || strings.HasPrefix(key, "pf:") || strings.HasPrefix(key, "live-panda-")
	if rail {
		b.Height(24).Radius(7).AccessSelected(active)
		if strings.HasPrefix(key, "pf:") {
			b.Grow(1).Basis(0).MinWidth(0).Height(28).PaddingX(2).Justify(ui.Center).Role(ui.RoleTab)
		}
	}
	switch {
	case active && rail:
		accent = liveRailInk()
		b.Background(liveSelectedSurface())
	case active:
		b.Background(accent.Alpha(0.18)).Border(1, accent.Alpha(0.55))
	case b.Hovered():
		b.Background(pal.pillHoverBg).Border(1, pal.pillBorder)
	case rail:
		b.Background(liveRailSurface())
	default:
		b.Background(pal.pillBg).Border(1, pal.pillBorder)
	}
	b.Children(func() {
		if platform != "" {
			livePlatformBadge(c, platform, 13)
		}
		rawText(c, title).FontSize(11).FontWeight(boldWeight(onOff(active, 600, 500))).
			TextColor(onOff(active, accent, pal.text)).SingleLine()
	})
	if b.Clicked() {
		onClick()
	}
}

// liveConfirmFor is how long a delete asked once waits for its second click.
const liveConfirmFor = 3 * time.Second

// liveConfirmBtn is a delete that asks once, against a slip: the first click
// turns it into 确认, red, and a second one within liveConfirmFor deletes.
func (a *app) liveConfirmBtn(c *ui.Context, l *liveApp, key string, icon *ui.SVG, size float32, label string, onConfirm func()) {
	left := liveConfirmFor - a.clockNow().Sub(l.confirmAt)
	armed := l.confirmKey == key && left > 0
	b := ui.ButtonBase(c.Key(key)).Height(size).Radius(size / 2).Center().FocusRing(false)
	if armed {
		c.After(left)
		b.PaddingX(7).Background(douyinAccent).Label(tl("确认删除")).Tooltip(tl("再点一次确认删除"))
		b.Children(func() {
			ui.Text(c, tl("确认")).FontSize(10.5).FontWeight(boldWeight(700)).TextColor(white).SingleLine()
		})
	} else {
		b.Width(size).Label(tl(label)).Tooltip(tl(label))
		if b.Hovered() {
			b.Background(pal.pillHoverBg)
		}
		b.Children(func() {
			ui.Icon(c, icon).Size(size*0.52, size*0.52).TextColor(pal.muted)
		})
	}
	if !b.Clicked() {
		return
	}
	if armed {
		l.confirmKey = ""
		onConfirm()
		return
	}
	l.confirmKey, l.confirmAt = key, a.clockNow()
}

func liveIconActionBtn(c *ui.Context, key string, icon *ui.SVG, label string, active bool, onClick func()) bool {
	b := ui.ButtonBase(c.Key(key)).Size(24, 24).Radius(6).Center().FocusRing(false).
		Label(tl(label)).Tooltip(tl(label))
	if b.Hovered() {
		b.Background(pal.pillHoverBg)
	}
	b.Children(func() {
		ui.Icon(c, icon).Size(12.5, 12.5).TextColor(onOff(active, pal.accent, pal.muted))
	})
	if b.Clicked() {
		onClick()
		return true
	}
	return false
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
