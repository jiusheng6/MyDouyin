package app

import (
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	livepkg "douyin/internal/live"
)

func TestLiveWindowPopOutAndDock(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a := env.a
	a.switchMode(modeLive)
	a.liveSetLayout(liveLayout2x2)
	for i, p := range []livepkg.Platform{livepkg.PlatformHuya, livepkg.PlatformDouyu, livepkg.PlatformBili, livepkg.PlatformDouyin} {
		a.liveOpenRoomInSlot(i, p, "669", "", "", "", "")
	}
	env.settle()
	l := a.ml
	cell := l.cells[1]
	vp := cell.pl.vp.(*fakeLiveVideoPlayer)
	gen := cell.wsGen
	if !vp.isMuted() {
		t.Fatal("second pane did not start muted")
	}
	var btn ui.Rect
	for _, n := range env.tt.AccessAll() {
		if n.Name == "独立窗口播放" && n.Bounds.Y < 160 && n.Bounds.X > btn.X {
			btn = n.Bounds
		}
	}
	if btn.W == 0 {
		t.Fatal("no pop-out button in top right pane")
	}
	env.tt.ClickAt(btn.X+btn.W/2, btn.Y+btn.H/2)
	env.settle()
	if len(l.windows) != 1 || l.layout != liveLayout2x2 || l.cells[1].hasRoom() || !l.cells[3].hasRoom() {
		t.Fatalf("after pop-out: windows=%d layout=%s second=%s", len(l.windows), l.layout, l.cells[1].platform)
	}
	lw := l.windows[0]
	if lw.cell != cell || cell.idx != -1 || cell.owner != lw || vp.isMuted() {
		t.Fatal("pop-out lost cell or kept pane muted")
	}
	check := func() {
		t.Helper()
		if cell.pl.vp != vp || vp.isClosed() || !vp.Playing() || cell.wsGen != gen || env.backend.activeDanmakuCount(cell.platform, cell.roomID) != 1 || env.backend.resolveCount(cell.platform, cell.roomID) != 1 {
			t.Fatal("moving a playing room restarted playback or chat")
		}
	}
	check()
	if got := a.liveOpenRoomInWindow(cell.platform, cell.roomID, "", "", "", ""); got != lw {
		t.Fatal("duplicate room opened a second window")
	}
	tt := ui.NewTester(lw.view, 1080, 680)
	tt.Frame()
	if err := tt.Click("收回主窗口"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	env.settle()
	if !lw.closed || len(l.windows) != 0 || l.layout != liveLayout2x2 || l.cells[1] != cell || cell.owner != nil || l.focusedSlot != 1 {
		t.Fatal("dock did not return to and focus the free pane")
	}
	lw.close()
	check()
}

func TestLiveWindowIndependentPlaybackAndChat(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a, b := env.a, env.backend
	a.now = nil // Use the tester's time base for flying messages.
	b.canSend[livepkg.PlatformBili] = true
	b.dmFeeds["bilibili:6"] = []livepkg.DanmakuMsg{{Text: "干杯", User: "观众", SuperChat: true, Price: 50, Color: 0xff00ff}}
	a.switchMode(modeLive)
	a.liveOpenRoomInSlot(0, livepkg.PlatformBili, "6", "", "", "", "")
	// Move before dispatching the resolve and chat callbacks.
	lw := a.liveOpenRoomInWindow(livepkg.PlatformBili, "6", "", "", "", "")
	second := a.liveOpenRoomInWindow(livepkg.PlatformHuya, "7", "", "", "", "")
	third := a.liveOpenRoomInWindow(livepkg.PlatformDouyu, "8", "", "", "", "")
	env.settle()
	if len(a.ml.windows) != 3 || a.ml.cells[0].hasRoom() || !a.liveAnyWindowPlaying() {
		t.Fatal("rooms did not open in three independent windows")
	}
	a.ml.globalMuted = true
	a.liveSetAllDanmaku(false)
	a.liveApplyVolume()
	a.switchMode(modeDouyin)
	env.settle()
	for _, w := range a.ml.windows {
		cell := w.cell
		if !cell.pl.vp.Playing() || cell.pl.vp.(*fakeLiveVideoPlayer).isMuted() || b.activeDanmakuCount(cell.platform, cell.roomID) != 1 {
			t.Fatalf("switching mode interrupted room %s", cell.roomID)
		}
	}
	cell := lw.cell
	if !cell.wsOnline || len(cell.bullets) != 1 || cell.bullets[0].Color != 0xff00ff {
		t.Fatal("in-flight SC did not follow the room")
	}
	tt := ui.NewTester(lw.view, 1080, 680)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	pixels := tt.Image().Pix
	colored := 0
	for i := 0; i < len(pixels); i += 4 {
		if pixels[i] > 180 && pixels[i+1] < 90 && pixels[i+2] > 180 {
			colored++
		}
	}
	if colored < 20 {
		t.Fatalf("no magenta SC rendered over the video: %d pixels", colored)
	}
	key := func(k ui.Key) { t.Helper(); tt.Key(0, k); tt.Frame() }
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatalf("click %s: %v", name, err)
		}
		tt.Frame()
	}
	key(ui.KeyM)
	if !cell.pl.vp.(*fakeLiveVideoPlayer).isMuted() || second.cell.pl.vp.(*fakeLiveVideoPlayer).isMuted() {
		t.Fatal("mute leaked across windows")
	}
	key(ui.KeyUp)
	if cell.volume != .05 || cell.muted || !tt.HasText("音量") || !tt.HasText("5%") {
		t.Fatalf("muted, then up: volume %g muted %v, texts %q", cell.volume, cell.muted, tt.Texts())
	}
	cell.volume = 1
	key(ui.KeyDown)
	if cell.volume != .95 || cell.muted || second.cell.volume != 1 || !a.ml.globalMuted {
		t.Fatal("volume was not local to the window")
	}
	if _, ok := tt.Access("音量 95%"); !ok {
		t.Fatal("volume feedback missing in the detached window")
	}
	key(ui.KeyUp)
	a.volumeStepPct = 1
	key(ui.KeyDown)
	if cell.volume != .99 || second.cell.volume != 1 {
		t.Fatalf("1%% step: first=%g second=%g", cell.volume, second.cell.volume)
	}
	tt.Key(ui.Shift, ui.KeyEqual)
	if cell.volume != 1 {
		t.Fatalf("volume up in detached live room = %g", cell.volume)
	}
	key(ui.KeySpace)
	if cell.pl.vp.Playing() || !third.cell.pl.vp.Playing() {
		t.Fatal("pause affected wrong window")
	}
	key(ui.KeySpace)
	key(ui.KeyB)
	if cell.danmakuOn || !second.cell.danmakuOn || !cell.wsOnline {
		t.Fatal("danmaku toggle interrupted chat or sibling")
	}
	key(ui.KeyX)
	if !tt.HasText("SC ¥50") || !tt.HasText("干杯") {
		t.Fatal("missing super chat in the window drawer")
	}
	cell.chatDraft = "来自独立窗口"
	tt.Frame()
	click("发送")
	env.settle()
	b.mu.Lock()
	sent := len(b.sentDanmaku) == 1 && b.sentDanmaku[0] == "6:来自独立窗口"
	b.mu.Unlock()
	if !sent {
		t.Fatal("chat was not sent to the window's room")
	}
	key(ui.KeyX)
	click("切换画质")
	click("超清")
	env.settle()
	tt.Frame()
	click("切换线路")
	click("备用线路 ALI")
	env.settle()
	tt.Frame()
	if cell.qualityID != "2000" || cell.lineID != "ali" || b.resolveCount(cell.platform, "6") != 3 || b.resolveCount(second.cell.platform, "7") != 1 {
		t.Fatalf("quality or line selection went to wrong room: %q %q", cell.qualityID, cell.lineID)
	}
	key(ui.KeyF)
	click("切换画质")
	key(ui.KeyEscape)
	if cell.menuOpen != "" || !lw.fullScreen() {
		t.Fatal("Escape should dismiss menu first")
	}
	key(ui.KeyEscape)
	if lw.fullScreen() {
		t.Fatal("Escape did not exit fullscreen")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyT)
	tt.Frame()
	if !lw.pinned || second.pinned {
		t.Fatal("pin shortcut was not local")
	}
	tt.RightClickAt(400, 300)
	tt.Frame()
	if err := tt.ChooseMenuItem("置顶窗口"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if lw.pinned {
		t.Fatal("could not unpin from context menu")
	}
	key(ui.KeyR)
	env.settle()
	if b.resolveCount(cell.platform, "6") != 4 {
		t.Fatal("refresh did not re-resolve stream")
	}
	second.awayMin = true
	if !a.liveAnyWindowAway() || !a.liveAnyWindowPlaybackActive() {
		t.Fatal("missing background playback")
	}
	old := second.cell.pl.vp.(*fakeLiveVideoPlayer)
	old.setErr(errors.New("decoder failed"))
	a.followVideo()
	env.settle()
	if !old.isClosed() || second.cell.fallbackStage != 1 || !second.cell.pl.vp.Playing() {
		t.Fatal("minimized window did not retry the H.264 candidate")
	}
	tt.Key(ui.Cmd, ui.KeyW)
	tt.Frame()
	if !lw.closed || len(a.ml.windows) != 2 || !third.cell.pl.vp.Playing() {
		t.Fatal("close affected sibling playback")
	}
	vp, gen := third.cell.pl.vp, third.cell.wsGen
	third.dockToMain()
	env.settle()
	if a.mode != modeLive || a.ml.cells[0].pl.vp != vp || !vp.Playing() || a.ml.cells[0].wsGen != gen {
		t.Fatal("docking from another mode interrupted the stream or chat")
	}
	a.liveClose()
	if !second.closed || vp.Playing() || len(a.liveWindows()) != 0 {
		t.Fatal("shutdown left windows playing")
	}
}

func TestLiveWindowFullGridAndDuplicateRoom(t *testing.T) {
	t.Parallel()
	env := newMyLiveTestEnv(t)
	a := env.a
	a.switchMode(modeLive)
	lw := a.liveOpenRoomInWindow(livepkg.PlatformHuya, "9", "", "", "", "")
	a.liveOpenRoomInSlot(0, livepkg.PlatformHuya, "9", "", "", "", "")
	env.settle()
	duplicate := a.ml.cells[0].pl.vp.(*fakeLiveVideoPlayer)
	if a.livePopOutCell(0) != lw || !duplicate.isClosed() || a.livePlaying() {
		t.Fatal("duplicate grid stream was not released")
	}
	for i, id := range []string{"1", "2", "3", "4", "5", "6", "7", "8", "10"} {
		a.liveOpenRoomInSlot(i, livepkg.PlatformDouyu, id, "", "", "", "")
	}
	env.settle()
	l := a.ml
	l.focusedSlot = 2
	replaced := l.cells[2].pl.vp.(*fakeLiveVideoPlayer)
	vp := lw.cell.pl.vp
	lw.dockToMain()
	if !replaced.isClosed() || l.cells[2].pl.vp != vp || !vp.Playing() || l.cells[3].roomID != "4" {
		t.Fatal("full grid did not replace only focused pane")
	}
}

func TestLiveWindowRoomMenusAndMinimumSize(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a := env.a
	a.switchMode(modeLive)
	a.liveOpenRoomInSlot(0, livepkg.PlatformHuya, "10", "", "", "", "")
	env.settle()
	original := a.ml.cells[0].pl.vp
	room := livepkg.SearchRoom{Platform: livepkg.PlatformDouyu, RoomID: "11", Anchor: "发现主播"}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			a.liveDiscoverRow(c, a.ml, room)
			a.liveChannelRow(c, a.ml, livepkg.Channel{ID: "sub", Platform: room.Platform, RoomID: room.RoomID, Name: "频道十一"})
		})
	}, 360, 160)
	tt.Frame()
	for _, label := range []string{"发现主播", "频道十一"} {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %s", label)
		}
		tt.RightClickAt(r.X+r.W/2, r.Y+r.H/2)
		tt.Frame()
		if err := tt.ChooseMenuItem("独立窗口打开"); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		tt.Frame()
		env.settle()
		if len(a.ml.windows) != 1 || a.ml.windows[0].cell.roomID != "11" || a.ml.cells[0].pl.vp != original || !original.Playing() {
			t.Fatal("room menu interrupted the grid or duplicated a window")
		}
	}
	child := ui.NewTester(a.ml.windows[0].view, liveMinWidth, liveMinHeight)
	child.Frame()
	child.Frame()
	for _, label := range []string{"收回主窗口", "关闭窗口", "互动", "全屏播放", "切换画质", "切换线路"} {
		if r, ok := child.Find(label); !ok || r.W <= 0 || r.X < 0 || r.X+r.W > liveMinWidth || r.Y+r.H > liveMinHeight {
			t.Errorf("minimum size clips %s: %v", label, r)
		}
	}
	env.tt.RightClickAt(760, 360)
	env.tt.Frame()
	if err := env.tt.ChooseMenuItem("独立窗口播放"); err != nil {
		t.Fatal(err)
	}
	env.settle()
	if len(a.ml.windows) != 2 || a.ml.windows[1].cell.pl.vp != original {
		t.Fatal("grid context menu lost the player")
	}
}

// #1874: the title bar lies over the picture, gone once the pointer leaves,
// and 屏幕尺寸 sizes the window by the picture.
func TestLiveWindowFloatingBarAndSizes(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a := env.a
	a.now = nil
	a.switchMode(modeLive)
	lw := a.liveOpenRoomInWindow(livepkg.PlatformHuya, "1874", "", "", "", "")
	env.settle()
	tt := ui.NewTester(lw.view, 960, 540)
	frame := func(name string) {
		t.Helper()
		tt.Frame()
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		shot(t, tt, name)
	}
	tt.Move(480, 200)
	frame("window-hover.png")
	rec, ok := tt.Find("开始录制")
	dock, shown := tt.Find("收回主窗口")
	if !ok || !shown || rec.Y < dock.Y+dock.H {
		t.Fatalf("under the pointer: 录制 %v, title bar %v", rec, dock)
	}
	tt.Move(-10, -10)
	frame("window-clean.png")
	if _, shown := tt.Find("收回主窗口"); shown {
		t.Fatal("the title bar stays after the pointer left")
	}
	tt.SetTitleBar(ui.TitleBar{Height: liveWindowBarH, Right: 138}) // Windows' buttons
	lw.chatOpen = true
	tt.Move(300, 200)
	frame("window-chat.png")
	if r, ok := tt.Find("收起互动栏"); !ok || r.Y < liveWindowBarH && r.X+r.W > 960-138 {
		t.Fatalf("互动's close button is under the window's: %v", r)
	}
	lw.chatOpen = false
	tt.RightClickAt(400, 300)
	tt.Frame()
	if err := tt.ChooseMenuItem("屏幕尺寸", "铺满去黑边"); err != nil || !lw.cell.isCover() {
		t.Fatalf("屏幕尺寸 menu: %v", err)
	}
	tt.Key(ui.Alt, ui.KeyEnter)
	if !lw.fullScreen() {
		t.Fatal("Alt+Enter did not go full screen")
	}

	d := mygo.Display{WorkArea: mygo.Rectangle{Width: 1707, Height: 1027}, ScaleFactor: 1.5}
	cur := mygo.Rectangle{X: 300, Y: 200, Width: 1000, Height: 700}
	for i, want := range []mygo.Rectangle{
		{X: 480, Y: 370, Width: 640, Height: 360},
		{X: 160, Y: 190, Width: 1280, Height: 720},
		{X: 0, Y: 67, Width: 1707, Height: 960}, // 1.5x is wider than the screen
	} {
		if got := liveWinSizes[i].bounds(1920, 1080, 0, cur, d); got != want {
			t.Errorf("%s: %v, want %v", liveWinSizes[i].label, got, want)
		}
	}
	if got := (liveWinSize{}).bounds(1920, 1080, 304, cur, d); got.Width != 1000 || got.Height != 392 {
		t.Errorf("beside 互动: %v", got)
	}
}

func TestLiveWindowSizeAndCascade(t *testing.T) {
	t.Parallel()
	env := newMyLiveTestEnv(t)
	a := env.a
	work := mygo.Rectangle{X: -1600, Y: 80, Width: 1600, Height: 900}
	if r := a.liveWindowBounds(work); r.Width != 1080 || r.Height != 680 {
		t.Fatalf("default bounds %v", r)
	}
	a.settingsSave.liveWindowSize = [2]int{920, 630}
	if err := a.flushSettings(); err != nil {
		t.Fatal(err)
	}
	other := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	other.loadSettings(a.settingsFile)
	r := other.liveWindowBounds(work)
	if r.Width != 920 || r.Height != 630 || r.X != -1260 || r.Y != 215 {
		t.Fatalf("restored bounds %v", r)
	}
	next := liveCascadeBounds(work, other.settingsSave.liveWindowSize, []mygo.Rectangle{r})
	third := liveCascadeBounds(work, other.settingsSave.liveWindowSize, []mygo.Rectangle{r, next})
	if next.X != r.X+28 || next.Y != r.Y+28 || third.X != r.X-28 || third.Y != r.Y-28 {
		t.Fatalf("cascade %v %v %v", r, next, third)
	}
}

// A window outlives the tab it was opened from showing another mode, or
// nothing at all: 收回主窗口 goes back to its own MyLive tab (#1810).
func TestLiveWindowDocksIntoItsOwnTab(t *testing.T) {
	open := func(t *testing.T) (*myLiveTestEnv, *browserTab, *browserTab, *liveWindow) {
		env := newMyLiveTestEnv(t)
		a := env.a
		a.setBrowserMode(true)
		liveTab := a.openModeBrowserTab(modeLive, false)
		if _, _, err := a.ml.follows.Add(livepkg.Channel{Platform: livepkg.PlatformHuya, RoomID: "1810", Name: "主播"}); err != nil {
			t.Fatal(err)
		}
		lw := a.liveOpenRoomInWindow(livepkg.PlatformHuya, "1810", "", "", "", "")
		env.settle()
		return env, liveTab, a.openModeBrowserTab(modeHongguo, false), lw
	}
	check := func(t *testing.T, env *myLiveTestEnv, l *liveApp, lw *liveWindow, cell *liveCell) {
		t.Helper()
		a, vp := env.a, cell.pl.vp
		if err := ui.NewTester(lw.view, 1080, 680).Click("收回主窗口"); err != nil {
			t.Fatal(err)
		}
		env.settle()
		if a.mode != modeLive || a.ml != l || a.browserActiveTab().ml != l || len(l.windows) != 0 || l.cells[0] != cell || cell.pl.vp != vp || !vp.Playing() {
			t.Fatalf("docked into mode %v, same hub %v, windows %d", a.mode, a.ml == l, len(l.windows))
		}
		env.tt.Frame() // the sidebar asks each window for its room
	}
	t.Run("another tab shows", func(t *testing.T) {
		env, liveTab, hg, lw := open(t)
		l, cell := liveTab.ml, lw.cell
		check(t, env, l, lw, cell)
		if len(env.a.browser.tabs) != 3 || hg.mode != modeHongguo || hg.hg == nil {
			t.Fatal("docking took over the tab that showed")
		}
	})
	t.Run("its tab closed", func(t *testing.T) {
		env, liveTab, _, lw := open(t)
		l, cell := liveTab.ml, lw.cell
		env.a.closeBrowserTab(liveTab.id)
		check(t, env, l, lw, cell)
		if len(env.a.browser.closed) != 0 {
			t.Fatal("the closed tab could be reopened over the docked one")
		}
	})
	t.Run("its tab turned to another mode", func(t *testing.T) {
		env, liveTab, _, lw := open(t)
		l, cell := liveTab.ml, lw.cell
		env.a.activateBrowserTab(liveTab.id)
		env.a.switchMode(modeHongguo)
		check(t, env, l, lw, cell)
	})
	t.Run("each mode with its own tabs", func(t *testing.T) { // #1731
		env, liveTab, hg, lw := open(t)
		env.a.browser.byMode = true
		l, cell := liveTab.ml, lw.cell
		env.a.closeBrowserTab(liveTab.id)
		check(t, env, l, lw, cell)
		if shown := env.a.browserShownTabs(); len(shown) != 1 || shown[0].ml != l || env.a.browserTabByID(hg.id) == nil {
			t.Fatalf("the bar shows %d tabs", len(shown))
		}
	})
	t.Run("tabs turned off", func(t *testing.T) {
		env, _, _, lw := open(t)
		a, cell := env.a, lw.cell
		a.openModeBrowserTab(modeLive, false)
		a.setBrowserMode(false)
		lw.dockToMain()
		env.settle()
		if a.mode != modeLive || a.ml.cells[0] != cell || !cell.pl.vp.Playing() {
			t.Fatal("the room plays on in a hub nothing shows")
		}
	})
}

// A window belongs to the tab it was opened from, whichever shows.
func TestWindowKeepsItsOwnTab(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a := env.a
	a.setBrowserMode(true)
	first := a.openModeBrowserTab(modeLive, false)
	lw := a.liveOpenRoomInWindow(livepkg.PlatformHuya, "1810", "", "", "", "")
	env.settle()
	a.openModeBrowserTab(modeLive, false)
	lw.close()
	if len(first.ml.windows) != 0 {
		t.Fatal("the closed live window is still listed")
	}
	bili := a.openModeBrowserTab(modeBili, false)
	bw := a.biliNewWindow()
	hongguo := a.openModeBrowserTab(modeHongguo, false)
	biliSwitchToBili(a) // a page opened from the window
	if a.browserActiveTab() != bili || hongguo.mode != modeHongguo {
		t.Fatal("browsing from the video window took over the tab that showed")
	}
	a.openModeBrowserTab(modeBili, false)
	bw.close()
	if len(bili.bili.windows) != 0 {
		t.Fatal("the closed video window is still listed")
	}
}

// #1916: a minimized main window builds no frame, so the rooms of MyLive's
// grid are followed as the other modes' players are: a stream that breaks
// meanwhile plays again before the window is back.
func TestLiveGridFollowedWhileMinimized(t *testing.T) {
	t.Parallel()
	env := newMyLiveTestEnv(t)
	a := env.a
	a.switchMode(modeLive)
	a.liveOpenRoomInSlot(0, livepkg.PlatformHuya, "6", "", "", "", "")
	env.settle()
	cell := a.ml.cells[0]
	a.awayMainMin = true
	a.syncFollowAway()
	t.Cleanup(func() { a.followAway(false) })
	if a.awayStop == nil {
		t.Fatal("a playing room is not followed while minimized")
	}
	broken := cell.pl.vp.(*fakeLiveVideoPlayer)
	broken.setErr(errors.New("decoder failed"))
	a.followVideo()
	drainPostedUntil(t, a, 5*time.Second, func() bool { return cell.pl.vp != nil && cell.pl.vp != videoPlayer(broken) })
	if !broken.isClosed() || !cell.pl.vp.Playing() {
		t.Fatal("the broken stream was not opened again")
	}
	a.liveToggleCellPlay(0)
	a.followVideo()
	if a.awayStop != nil {
		t.Fatal("still followed with its only room paused")
	}
}
