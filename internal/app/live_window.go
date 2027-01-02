package app

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	livepkg "douyin/internal/live"
)

// A cell owns the stream and chat. Only its presentation changes on a move.
type liveWindow struct {
	menus                   barMenus // its bar menus (#1296)
	id                      uint64
	app                     *app
	home                    *liveApp // lists it; another tab's may be app.ml (#1810)
	win                     *mygo.Window
	cell                    *liveCell
	pinned, winFS, chatOpen bool
	awayMin, awayOff        bool
	chatOver, buttonsHide   bool // 互动 lies over the picture; see syncButtons
	winBg, toast            string
	blurClick               blurResumeClick
	press                   livePress
	closed                  bool
}

var newLiveOSWindow func(*liveWindow)

func init() { newLiveOSWindow = (*liveWindow).ensureOSWindow }

func (l *liveApp) findRoomWindow(platform livepkg.Platform, roomID string) *liveWindow {
	for _, lw := range l.windows {
		if lw.cell.platform == platform && livepkg.SameRoomID(platform, lw.cell.roomID, roomID) {
			return lw
		}
	}
	return nil
}

func (l *liveApp) findBroadcastWindow(room liveChanDrag) *liveWindow {
	for _, lw := range l.windows {
		if lw.cell.matchesBroadcast(room) {
			return lw
		}
	}
	return nil
}

func (cell *liveCell) detachSurface() {
	cell.stopChatTranslation()
	cell.surface.hide()
	cell.surface = nativeSurface{}
	cell.menuOpen, cell.hud = "", hgStageHUD{}
	cell.volumeUntil = time.Time{}
	cell.chatBox = ui.Handle{}
	cell.pandaKeyBox = ui.Handle{}
	cell.occludedSince = time.Time{}
}

func (a *app) liveNewWindow(cell *liveCell) *liveWindow {
	l := a.ml
	l.nextWinID++
	lw := &liveWindow{id: l.nextWinID, app: a, home: l, cell: cell}
	cell.owner, cell.idx = lw, -1
	l.windows = append(l.windows, lw)
	return lw
}

func (a *app) livePopOutCell(slotIdx int) *liveWindow {
	l := a.ml
	cell := l.gridCell(slotIdx)
	if !cell.hasRoom() {
		return nil
	}
	if lw := l.findBroadcastWindow(liveChanDrag{Platform: cell.platform, RoomID: cell.roomID, VideoID: cell.videoID}); lw != nil {
		a.liveCloseCell(slotIdx)
		lw.focus()
		return lw
	}
	if l.pipSlot == slotIdx {
		a.liveClosePip()
	}
	cell.detachSurface()
	l.cells[slotIdx] = newLiveCell(slotIdx)
	l.cells[slotIdx].volume = cell.volume
	lw := a.liveNewWindow(cell)
	if cell.muted && cell.volume > 0 {
		cell.muted = false
	}
	cell.applyVolume(cell.volume, cell.muted)
	if cell.occludedSuspended {
		a.liveResumeOccludedCell(cell)
	}
	a.liveSlotEmptied(slotIdx)
	newLiveOSWindow(lw)
	return lw
}

func (a *app) liveOpenRoomInWindow(platform livepkg.Platform, roomID, title, anchor, cover, channelID string) *liveWindow {
	return a.liveOpenVideoInWindow(liveChanDrag{Platform: platform, RoomID: roomID, Title: title, Name: anchor, Cover: cover, ChanID: channelID})
}

func (a *app) liveOpenVideoInWindow(room liveChanDrag) *liveWindow {
	room.RoomID = strings.TrimSpace(room.RoomID)
	if !livepkg.IsLivePlatform(room.Platform) || room.RoomID == "" {
		return nil
	}
	l := a.ensureLive()
	if lw := l.findBroadcastWindow(room); lw != nil {
		lw.focus()
		return lw
	}
	for i, cell := range l.cells {
		if cell.matchesBroadcast(room) {
			return a.livePopOutCell(i)
		}
	}
	lw := a.liveNewWindow(newLiveCell(-1))
	lw.cell.volume = a.liveInitialVolume(-1)
	a.liveOpenBroadcastForCell(lw.cell, room)
	newLiveOSWindow(lw)
	return lw
}

func (lw *liveWindow) dockToMain() {
	if lw.closed {
		return
	}
	a, cell := lw.app, lw.cell
	a.showSession(&browserTab{mode: modeLive, ml: lw.home})
	l := a.ml
	i := slices.IndexFunc(l.cells[:], func(c *liveCell) bool { return !c.hasRoom() })
	if i < 0 {
		i = l.focusedSlot
	}
	if l.pipSlot == i {
		a.liveClosePip()
	}
	l.cells[i].clearRoom()
	cell.detachSurface()
	lw.dismissPandaSave()
	lw.cell = nil
	cell.owner, cell.idx = nil, i
	l.cells[i] = cell
	l.maximizedSlot, l.fullscreenRestoresGrid = -1, false
	l.revealSlot(i)
	a.liveApplyVolume()
	lw.close()
	a.showMain()
}

func (lw *liveWindow) dismissPandaSave() bool {
	if l := lw.app.ml; l != nil && lw.cell != nil && l.bookmarks.menu != nil &&
		l.bookmarks.menu.key == pandaSaveKey(fmt.Sprintf("live-win-%d", lw.id), lw.cell.roomID) {
		l.bookmarks.menu = nil
		return true
	}
	return false
}

func (lw *liveWindow) close() {
	if lw.closed {
		return
	}
	lw.dismissPandaSave()
	lw.closed = true
	a := lw.app
	lw.home.windows = slices.DeleteFunc(lw.home.windows, func(w *liveWindow) bool { return w == lw })
	if cell := lw.cell; cell != nil {
		cell.detachSurface()
		cell.clearRoom()
		cell.owner = nil
		lw.cell = nil
	}
	if w := lw.win; w != nil {
		lw.win = nil
		w.Close()
	}
	a.syncAwake()
	a.syncFollowAway()
	a.redraw()
}

func (a *app) liveWindows() []*liveWindow {
	if a.ml == nil {
		return nil
	}
	return a.ml.windows
}

func (a *app) liveInvalidateWindows() {
	for _, lw := range a.liveWindows() {
		if lw.win != nil {
			lw.win.Invalidate()
		}
	}
}

func (a *app) liveCloseAllWindows() {
	for _, lw := range slices.Clone(a.liveWindows()) {
		lw.close()
	}
}

func (a *app) liveAnyWindowPlaying() bool {
	for _, lw := range a.liveWindows() {
		if vp := lw.cell.pl.vp; vp != nil && vp.Playing() {
			return true
		}
	}
	return false
}

func (a *app) liveAnyWindowAway() bool {
	for _, lw := range a.liveWindows() {
		if lw.awayMin || lw.awayOff || lw.win != nil && lw.win.IsMinimized() {
			return true
		}
	}
	return false
}

func (a *app) liveAnyWindowPlaybackActive() bool {
	return slices.ContainsFunc(a.liveWindows(), func(lw *liveWindow) bool { return lw.cell.playbackActive() })
}

// playbackActive reports whether cell plays, or is about to.
func (cell *liveCell) playbackActive() bool {
	retrying := cell.autoReconnects > 0 && cell.autoReconnects < liveMaxReconnects && cell.state != livepkg.StateOffline
	return !cell.paused && (cell.pl.vp != nil || cell.loading || retrying)
}

func (a *app) liveFollowWindows(follow func(videoPlayer)) {
	for _, lw := range a.liveWindows() {
		cell := lw.cell
		if !cell.paused && cell.pl.vp != nil {
			follow(cell.pl.vp)
		}
		a.liveCheckCell(nil, cell, a.clockNow())
	}
}

const liveMinWidth, liveMinHeight = 480, 270

func (a *app) liveWindowBounds(work mygo.Rectangle) mygo.Rectangle {
	var taken []mygo.Rectangle
	for _, lw := range a.liveWindows() {
		if lw.win != nil && !lw.win.IsMinimized() {
			taken = append(taken, lw.win.Bounds())
		}
	}
	return liveCascadeBounds(work, a.settingsSave.liveWindowSize, taken)
}

func liveCascadeBounds(work mygo.Rectangle, size [2]int, taken []mygo.Rectangle) mygo.Rectangle {
	if size[0] < liveMinWidth || size[1] < liveMinHeight {
		size = [2]int{1080, 680}
	}
	r := mygo.Rectangle{Width: max(liveMinWidth, min(size[0], work.Width)), Height: max(liveMinHeight, min(size[1], work.Height))}
	x, y := max(0, work.Width-r.Width)/2, max(0, work.Height-r.Height)/2
	for i := 0; i <= len(taken); i++ {
		d := ((i + 1) / 2) * 28
		if i%2 == 0 {
			d = -d
		}
		r.X = work.X + x + min(x, max(-x, d))
		r.Y = work.Y + y + min(y, max(-y, d))
		if !slices.ContainsFunc(taken, func(b mygo.Rectangle) bool { return math.Abs(float64(b.X-r.X)) < 2 && math.Abs(float64(b.Y-r.Y)) < 2 }) {
			break
		}
	}
	return r
}

func (lw *liveWindow) ensureOSWindow() {
	a := lw.app
	if a.win == nil || lw.win != nil || lw.closed {
		return
	}
	lw.winBg = a.paletteFor(a.isDarkFor(modeLive), modeLive).bgHex
	r := a.liveWindowBounds(mygo.Screen.DisplayMatching(a.win.Bounds()).WorkArea)
	opts := mygo.WindowOptions{
		Title:    rawStr(a.osWindowTitle(lw.cell.displayTitle())),
		Position: &mygo.Point{X: r.X, Y: r.Y},
		Width:    r.Width, Height: r.Height,
		MinWidth: liveMinWidth, MinHeight: liveMinHeight,
		BackgroundColor: lw.winBg,
		Content:         ui.View(lw.view),
	}
	hidePlayerTitleBar(&opts, liveWindowBarH)
	w := a.newWindow(opts)
	lw.win = w
	last := [2]int{r.Width, r.Height}
	w.OnResize(func() {
		if lw.win != w || w.IsFullScreen() || w.IsMaximized() || w.IsMinimized() {
			return
		}
		width, height := w.Size()
		size := [2]int{width, height}
		if width >= liveMinWidth && height >= liveMinHeight && size != last {
			last = size
			a.settingsSave.liveWindowSize = size
			a.saveSettings()
		}
	})
	w.OnMinimize(func() { lw.awayMin = true; a.syncFollowAway() })
	w.OnRestore(func() { lw.awayMin = false; a.syncFollowAway() })
	w.OnBlur(func() { lw.awayOff = true; a.syncFollowAway(); a.windowBlurred() })
	w.OnFocus(func() { lw.awayOff = false; a.cameBack(); a.syncFollowAway() })
	w.OnLeaveFullScreen(func() {
		if lw.win == w {
			w.SetAlwaysOnTop(lw.pinned)
			w.Invalidate()
		}
	})
	w.OnClose(func(*mygo.CloseEvent) {
		if lw.win == w && lw.cell != nil {
			lw.cell.detachSurface()
		}
	})
	w.OnClosed(func() {
		if lw.win == w {
			lw.win = nil
			lw.close()
		}
	})
}

func (lw *liveWindow) focus() {
	if w := lw.win; w != nil {
		if w.IsMinimized() {
			w.Restore()
		}
		w.Show()
		w.Focus()
		w.Invalidate()
	}
}

func (lw *liveWindow) fullScreen() bool {
	if lw.win != nil {
		return lw.win.IsFullScreen()
	}
	return lw.winFS
}

func (lw *liveWindow) toggleFullScreen() {
	lw.winFS = !lw.fullScreen()
	if lw.win != nil {
		lw.win.SetFullScreen(lw.winFS)
	}
}

// livePress is a press on the picture. dragged outlives it, for the next
// press not to count as the second click of a double one.
type livePress struct {
	x, y          float32
	down, dragged bool
}

var liveSystemDrag = startPipSystemDrag

// pictureDrag moves the window by its picture (#1914), as 小窗's does: from
// 4 px on the system moves it, or SetPosition where it cannot.
func (lw *liveWindow) pictureDrag(ev ui.InputEvent) bool {
	p := &lw.press
	if ev.Button != 0 {
		return false
	}
	switch ev.Kind {
	case ui.InputPointerDown:
		*p = livePress{x: ev.X, y: ev.Y, down: !lw.fullScreen()}
		return p.down
	case ui.InputPointerUp:
		took := p.down
		p.down = false
		return took
	case ui.InputPointerMove:
		if !p.down {
			return false
		}
		dx, dy := ev.X-p.x, ev.Y-p.y
		if !p.dragged {
			if dx*dx+dy*dy < 16 {
				return true
			}
			// The system can send a canceled release while it takes the drag.
			p.down, p.dragged = false, true
			if liveSystemDrag(lw.win) {
				return true
			}
			p.down = true
		}
		if lw.win != nil {
			zoom := lw.app.fitZoom()
			x, y := lw.win.Position()
			lw.win.SetPosition(x+int(math.Round(float64(dx*zoom))), y+int(math.Round(float64(dy*zoom))))
		}
		return true
	}
	return false
}

func (lw *liveWindow) togglePin() {
	lw.pinned = !lw.pinned
	if lw.win != nil {
		lw.win.SetAlwaysOnTop(lw.pinned)
	}
	lw.toast = onOff(lw.pinned, "直播窗口已置顶", "已取消直播窗口置顶")
}

func (lw *liveWindow) nudge(d float64) {
	lw.app.liveNudgeVolumeForCell(lw.cell, d)
}

func (lw *liveWindow) menu(m *ui.Menu) {
	a, cell := lw.app, lw.cell
	if lw.closed {
		return
	}
	if m.Item(tl(onOff(cell.paused, "继续播放", "暂停播放"))).Shortcut(0, ui.KeySpace).Chosen() {
		a.liveTogglePlayForCell(cell)
	}
	if m.Item(tl("刷新画面")).Shortcut(0, ui.KeyR).Chosen() {
		a.liveReloadForCell(cell)
	}
	if cell.supportsDanmaku() {
		if m.Item(tl("本窗弹幕")).Checked(cell.danmakuOn).Shortcut(0, ui.KeyB).Chosen() {
			a.liveToggleDanmakuForCell(cell)
		}
		if m.Item(tl("互动")).Checked(lw.chatOpen).Shortcut(0, ui.KeyX).Chosen() {
			lw.chatOpen = !lw.chatOpen
		}
	}
	a.liveStreamMenu(m, cell)
	a.liveDelaySubmenu(m, cell)
	liveOrientationSubmenu(m, cell)
	m.Submenu(tl("屏幕尺寸"), lw.sizeMenu)
	m.Separator()
	if m.Item(tl("置顶窗口")).Checked(lw.pinned).Shortcut(ui.Cmd|ui.Shift, ui.KeyT).Chosen() {
		lw.togglePin()
	}
	if m.Item(tl(onOff(lw.fullScreen(), "退出全屏", "全屏播放"))).Shortcut(0, ui.KeyF).Chosen() {
		lw.toggleFullScreen()
	}
	if m.Item(tl("收回主窗口")).Chosen() {
		lw.dockToMain()
		return
	}
	if m.Item(tl("复制直播间链接")).Chosen() {
		lw.toast = "已复制直播间链接"
		if err := copyText(cell.liveWatchURL()); err != nil {
			lw.toast = "复制失败：" + err.Error()
		}
	}
	if m.Item(tl("关闭窗口")).Shortcut(ui.Cmd, ui.KeyW).Danger().Chosen() {
		lw.close()
	}
}

func (lw *liveWindow) shortcuts(c *ui.Context, root ui.Element) {
	a, cell := lw.app, lw.cell
	once := func(fn func()) func() {
		return func() {
			if !lw.closed && !c.ShortcutRepeated() {
				fn()
			}
		}
	}
	c.OnWindowShortcut(ui.Cmd, ui.KeyW, once(lw.close))
	a.windowPinKeys(c, true, func() {
		if !lw.closed {
			lw.togglePin()
		}
	})
	c.OnShortcut(0, ui.KeyEscape, once(func() {
		if lw.dismissPandaSave() {
			return
		}
		if lw.menus.dismiss() { // a bar's menu first (#1296)
		} else if cell.scOpen {
			cell.scOpen = false
		} else if lw.fullScreen() {
			lw.toggleFullScreen()
		}
	}))
	if c.Focused(cell.pandaKeyBox) || lw.chatOpen && c.Focused(cell.chatBox) {
		return
	}
	play := once(func() { a.liveTogglePlayForCell(cell) })
	root.OnShortcut(0, ui.KeySpace, play)
	c.OnShortcut(0, ui.KeySpace, play)
	c.OnShortcut(0, ui.KeyF, once(lw.toggleFullScreen))
	c.OnShortcut(ui.Alt, ui.KeyEnter, once(lw.toggleFullScreen))
	for _, s := range liveWinSizes {
		c.OnShortcut(s.mods, s.key, once(func() { lw.resize(s) }))
	}
	c.OnShortcut(0, ui.Key5, once(lw.toggleMaximize))
	c.OnShortcut(0, ui.Key6, once(lw.toggleMaximize)) // PotPlayer's 最大化|还原
	c.OnShortcut(0, ui.KeyR, once(func() { a.liveReloadForCell(cell) }))
	c.OnShortcut(liveRotateKey.mods, liveRotateKey.key, once(func() { a.liveRotateCell(cell) }))
	c.OnShortcut(liveResetRotationKey.mods, liveResetRotationKey.key, once(func() { a.liveResetCellRotation(cell) }))
	c.OnShortcut(0, ui.KeyD, once(func() { a.liveToggleDelayMenu(cell) }))
	if cell.supportsDanmaku() {
		c.OnShortcut(0, ui.KeyB, once(func() { a.liveToggleDanmakuForCell(cell) }))
		c.OnShortcut(0, ui.KeyX, once(func() { lw.chatOpen = !lw.chatOpen }))
	}
	c.OnShortcut(0, ui.KeyM, once(func() { a.liveToggleMuteForCell(cell) }))
	a.volumeKeys(c, true, func(d float64) { a.liveNudgeVolumeForCell(cell, d) })
	a.appMuteKeys(c)
}

const (
	liveWindowBarH  = 32
	liveWindowChatW = 304
)

// liveWinSize is a choice of 屏幕尺寸, on PotPlayer's keys: times the
// picture's own size, a share of the screen, or, neither set, the window's
// width with the height that fits the picture.
type liveWinSize struct {
	label         string
	mods          ui.Modifiers
	key           ui.Key
	times, screen float64
}

var liveWinSizes = []liveWinSize{
	{"0.5 倍", 0, ui.Key1, 0.5, 0},
	{"1 倍（原始大小）", 0, ui.Key2, 1, 0},
	{"1.5 倍", 0, ui.Key3, 1.5, 0},
	{"2 倍", 0, ui.Key4, 2, 0},
	{"显示器 30%", ui.Alt, ui.Key1, 0, 0.30},
	{"显示器 45%", ui.Alt, ui.Key2, 0, 0.45},
	{"显示器 60%", ui.Alt, ui.Key3, 0, 0.60},
	{"显示器 75%", ui.Alt, ui.Key4, 0, 0.75},
}

// bounds is where a window at cur goes for a picture w×h pixels beside
// chatW of 互动: about the same centre, whole on the screen.
func (s liveWinSize) bounds(w, h, chatW int, cur mygo.Rectangle, d mygo.Display) mygo.Rectangle {
	pw, ph, work := float64(w), float64(h), d.WorkArea
	fit := func(share float64) float64 {
		return min(float64(work.Width-chatW)*share/pw, float64(work.Height)*share/ph)
	}
	k := float64(cur.Width-chatW) / pw
	if s.times > 0 {
		k = s.times / d.ScaleFactor
	} else if s.screen > 0 {
		k = fit(s.screen)
	}
	k = min(k, fit(1))
	r := mygo.Rectangle{Width: max(liveMinWidth, int(math.Round(pw*k))+chatW), Height: max(liveMinHeight, int(math.Round(ph*k)))}
	r.X, r.Y = cur.X+(cur.Width-r.Width)/2, cur.Y+(cur.Height-r.Height)/2
	return insideWork(r, work)
}

func (lw *liveWindow) resize(s liveWinSize) {
	w, vp := lw.win, lw.cell.pl.vp
	if w == nil || vp == nil || lw.fullScreen() {
		return
	}
	pw, ph := vp.Size()
	pw, ph = rotatedVideoSize(pw, ph, lw.cell.rotation.turns)
	if pw <= 0 || ph <= 0 { // no picture yet
		return
	}
	if w.IsMaximized() {
		w.Unmaximize()
	}
	chatW := 0
	if lw.chatOpen {
		chatW = int(liveWindowChatW * lw.app.fitZoom())
	}
	cur := w.ContentBounds()
	w.SetContentBounds(s.bounds(pw, ph, chatW, cur, mygo.Screen.DisplayMatching(cur)))
}

func (lw *liveWindow) toggleMaximize() {
	if lw.win != nil && !lw.fullScreen() {
		lw.win.ToggleMaximize()
	}
}

func (lw *liveWindow) sizeMenu(m *ui.Menu) {
	full, cell := lw.fullScreen(), lw.cell
	for i, s := range liveWinSizes {
		if i == 4 {
			m.Separator()
		}
		if m.Item(tl(s.label)).Shortcut(s.mods, s.key).Disabled(full).Chosen() {
			lw.resize(s)
		}
	}
	m.Separator()
	if m.Item(tl("窗口贴合画面比例")).Disabled(full).Chosen() {
		lw.resize(liveWinSize{})
	}
	if m.Item(tl("铺满去黑边")).Checked(cell.isCover()).Chosen() {
		cell.videoFit = onOff(cell.isCover(), "contain", "cover")
	}
	m.Separator()
	if m.Item(tl("最小化")).Chosen() && lw.win != nil {
		lw.win.Minimize()
	}
	if m.Item(tl("最大化 / 还原")).Shortcut(0, ui.Key5).Disabled(full).Chosen() {
		lw.toggleMaximize()
	}
	if m.Item(tl(onOff(full, "退出全屏", "全屏播放"))).Shortcut(ui.Alt, ui.KeyEnter).Chosen() {
		lw.toggleFullScreen()
	}
}

// topBar floats over the picture, showing and hiding with the bar below it. Its
// words are the size of the tags under it (#1936).
func (lw *liveWindow) topBar(c *ui.Context, alpha float32, want bool) {
	w, _ := c.Size()
	row := ui.Row(c.Key("live-win-title")).Absolute().Top(0).Left(0).Right(0).Height(liveWindowBarH).Gap(6).AlignItems(ui.Center).
		Opacity(alpha).Gradient(ui.RGBA(0, 0, 0, 0.72), ui.RGBA(0, 0, 0, 0), 180).DragWindow()
	if !want {
		row.PassThrough()
	}
	bar := c.TitleBar()
	right := bar.Right
	if lw.chatOpen { // 互动 is at the window's right, under its buttons
		right = onOff(lw.chatOver, float32(liveWindowChatW), 0)
	}
	row.Padding(0, 8+right, 0, 8+bar.Left).Children(func() {
		livePlatformBadge(c, lw.cell.platform, 14).Tooltip(tl(livePlatformLabel(lw.cell.platform)))
		if lw.cell.plan.IsAdult {
			pandaAgeBadge(c)
		}
		rawText(c, lw.cell.displayTitle()).FontSize(11).FontWeight(500).TextColor(white).SingleLine().Grow(1).Shrink(1).MinWidth(0)
		if lw.cell.platform == livepkg.PlatformPandaLive {
			lw.app.pandaPlayerSave(c, lw.app.ml, lw.cell, fmt.Sprintf("live-win-%d", lw.id))
		}
		if livepkg.IsDesktopOnly(lw.cell.platform) && iconButton(c.Key("live-win-browser"), iconLink, 12, white, "在浏览器中观看").Tooltip(tl("在浏览器中观看")).Clicked() {
			lw.app.liveOpenBrowser(lw.cell)
		}
		if lw.cell.showQuality(false, false, w) {
			lw.app.liveCellQualityMenu(c, lw.app.ml, lw.cell, "live-win", false, w)
		}
		dock := ui.ButtonBase(c.Key("live-win-dock")).Height(22).PaddingX(7).Radius(6).Shrink(0).Center().FocusRing(false).Label(tl("收回主窗口"))
		if dock.Hovered() {
			dock.Background(ui.RGBA(255, 255, 255, 0.12))
		}
		if dock.Children(func() { ui.Text(c, tl("收回主窗口")).FontSize(11).FontWeight(500).TextColor(white).SingleLine() }).Clicked() {
			lw.dockToMain()
			return
		}
		label := onOff(lw.pinned, "取消置顶", "置顶")
		if iconButton(c.Key("live-win-pin"), onOff(lw.pinned, iconPinFilled, iconPin), 12, onOff(lw.pinned, pal.accent, white), label).Tooltip(tl(label)).Clicked() {
			lw.togglePin()
		}
		// Beside the window's own close button at the right, a second would be one too many.
		if bar.Right == 0 && iconButton(c.Key("live-win-close"), iconClose, 12, white, "关闭窗口").Tooltip(tl("关闭窗口")).Clicked() {
			lw.close()
		}
	})
}

// syncButtons hides Windows' minimize, maximize and close buttons with the
// title bar; over 互动 they stay.
func (lw *liveWindow) syncButtons(shown bool) {
	if hide := !shown && !lw.chatOpen; lw.win != nil && hide != lw.buttonsHide {
		lw.buttonsHide = hide
		lw.win.SetWindowButtonsAutoHide(hide)
	}
}

func (lw *liveWindow) view(c *ui.Context) {
	if lw.closed {
		return
	}
	a, cell := lw.app, lw.cell
	a.beginMenus(&lw.menus)
	prev := pal
	defer func() { pal = prev }()
	pal = a.paletteFor(a.isDarkFor(modeLive), modeLive)
	t := onOff(pal.dark, baseDark, baseLight)
	t.Background, t.Text, t.TextMuted = ui.Color{}, pal.text, pal.muted
	t.Accent, t.AccentText = pal.accent, white
	t.Inverse, t.InverseText = onOff(pal.dark, white, ui.Hex("#11141e")), onOff(pal.dark, ui.Hex("#11141e"), white)
	t.Selection = pal.accent.Alpha(.35)
	t.Font = a.themeFont()
	if lw.win != nil && lw.winBg != pal.bgHex {
		lw.winBg = pal.bgHex
		_ = lw.win.SetBackgroundColor(pal.bgHex)
	}
	zoom := a.fitZoom()
	c.SetZoom(zoom)
	syncPlayerTitleBar(lw.win, liveWindowBarH, zoom, pal.dark || !lw.chatOpen) // light on the picture
	c.SetTheme(&t)
	key := fmt.Sprintf("live-win-%d", lw.id)
	root := ui.Column(c.Key(key)).Fill().Font(t.Font)
	lw.shortcuts(c, root)
	if lw.closed {
		return
	}
	a.liveTickCell(c, cell, a.clockNow())
	a.syncAwake()
	cell.surface.begin(lw.win)
	defer cell.surface.end()
	lw.chatOver = root.Bounds().W < 640
	root.Children(func() {
		ui.Row(c.Key(key + "-body")).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
			ui.Column(c.Key(key + "-picture")).Grow(1).MinWidth(0).Children(func() { a.liveCellStage(c, a.ml, cell, key) })
			if lw.chatOpen && !lw.closed {
				chat := ui.Column(c.Key(key + "-chat")).Width(liveWindowChatW)
				if lw.chatOver {
					chat.Absolute().Top(0).Bottom(0).Right(0)
				}
				chat.Children(func() {
					if c.TitleBar().Right > 0 { // clear of the window's buttons
						ui.Box(c.Key(key + "-chat-top")).Height(liveWindowBarH).Background(pal.raised).DragWindow()
					}
					ui.Row(c.Key(key + "-chat-body")).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
						a.liveCellChat(c, a.ml, cell, func() { lw.chatOpen = false })
					})
				})
			}
		})
	})
	if lw.toast != "" {
		c.Toast(tl(lw.toast))
		lw.toast = ""
	}
}
