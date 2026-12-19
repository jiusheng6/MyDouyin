package app

import (
	"io"
	"testing"
	"time"

	livepkg "douyin/internal/live"
	"github.com/egoist/mygo/ui"
)

func TestMyLivePandaDiscoverSelection(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a, tt, backend := env.a, env.tt, env.backend
	const p = livepkg.PlatformPandaLive
	rm := livepkg.SearchRoom{Platform: p, RoomID: "stage", State: livepkg.StateLive, Anchor: "별빛 Radio", Category: "ind", Title: "오늘도 반가워요", Online: 437, IsAdult: true}
	backend.pandaNick = "Preview"
	backend.searchResults = []livepkg.SearchRoom{rm}
	backend.plans["pandalive:stage"] = pandaQualityPlan("1080")
	a.switchMode(modeLive)
	a.livePandaBrowse(true)
	env.settle()
	// The creator's avatar and name open the profile. Neither may fall
	// through to the underlying play surface, even when already playing.
	profile := func() {
		t.Helper()
		r, ok := tt.Find(rm.Anchor)
		if !ok || r.X >= 288 {
			t.Fatal("missing sidebar profile")
		}
		tt.ClickAt(r.X+14, r.Y+r.H/2)
		env.settle()
		if a.ml.profile == nil || !tt.HasText("@stage") {
			t.Fatal("missing profile")
		}
		a.liveEscape()
		env.settle()
	}
	profile()
	if backend.resolveCount(p, "stage") != 0 {
		t.Fatal("inspecting a creator started playback")
	}
	click := func() {
		t.Helper()
		r, ok := tt.Find("437")
		if !ok || r.X >= 288 {
			t.Fatal("missing sidebar room")
		}
		tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		env.settle()
	}
	click()
	cell := a.ml.cells[0]
	stream, load, ws := cell.pl.vp, cell.loadGen, cell.wsGen
	if stream == nil || !tt.HasText("播放中") || !tt.HasText("19+") || !tt.HasText("437") || tt.HasText("ind · ") {
		t.Fatal("missing or mislabeled active room")
	}
	cell.chatDraft = "draft"
	profile()
	click()
	if cell.pl.vp != stream || cell.loadGen != load || cell.wsGen != ws || cell.chatDraft != "draft" || backend.resolveCount(p, "stage") != 1 {
		t.Fatal("repeat click restarted PandaLive or cleared the draft")
	}
	a.liveToggleCellPlay(0)
	env.settle()
	click()
	if !cell.paused || !tt.HasText("已暂停") || cell.pl.vp != stream {
		t.Fatal("selecting paused room restarted playback")
	}
}

func TestPandaRailLabelsAndActions(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a, tt, b := env.a, env.tt, env.backend
	const p = livepkg.PlatformPandaLive
	const title = "[녹] 오늘도 반가워요"
	b.pandaNick = "Preview"
	b.searchResults = []livepkg.SearchRoom{
		{Platform: p, RoomID: "stage", Anchor: "별빛 Radio", Title: title, State: livepkg.StateLive, PandaRoomType: livepkg.PandaFan, IsAdult: true, Online: 12},
		{Platform: p, RoomID: "second", Anchor: "Summer", Title: "Evening live", State: livepkg.StateLive, IsAdult: true, Online: 425},
		{Platform: p, RoomID: "third", Anchor: "Music", Title: "Weekend", State: livepkg.StateLive, PandaRoomType: livepkg.PandaCharge, IsAdult: true, PandaReplay: true, Online: 56},
	}
	b.plans["pandalive:stage"] = pandaQualityPlan("1080")
	a.orbit.theme = "dark"
	a.switchMode(modeLive)
	a.livePandaBrowse(true)
	env.settle()
	if err := tt.Click("12"); err != nil {
		t.Fatal(err)
	}
	env.settle()
	l := a.ml
	l.discoverResults = b.searchResults
	l.bookmarks.set("stage", true)
	defer setUILang(langChinese)
	for _, lang := range []string{langChinese, langEnglish} {
		setUILang(lang)
		env.settle()
		shot(t, tt, "panda-rail-"+lang+".png")
		age, ok := tt.Find("19+")
		if !ok || age.X >= 288 {
			t.Fatalf("missing age badge %v", age)
		}
		sub, shown := tt.Find(title)
		btn, found := tt.Find(tl("管理关注与订阅"))
		if !shown || !found || sub.W < 80 || sub.X+sub.W > btn.X || sub.Y < age.Y+age.H-1 {
			t.Fatalf("%s title collided with age or action: %v %v %v", lang, age, sub, btn)
		}
		var right float32
		for _, text := range []string{"播放中", "疑似录播", "粉丝房"} {
			r, ok := tt.Find(tl(text))
			if !ok || r.X < right || r.X+r.W > 280 || r.Y < sub.Y+sub.H-1 || r.Y < btn.Y+btn.H {
				t.Fatalf("%s misplaced %s: %v after %v, title=%v action=%v", lang, text, r, right, sub, btn)
			}
			right = r.X + r.W
		}
		l.discoverResults[0].PasswordRequired = true
		env.settle()
		if r, ok := tt.Find(tl("粉丝房 · 密码")); !ok || r.X+r.W > 275 {
			t.Fatalf("%s combined password and fan badge overflows: %v", lang, r)
		}
		l.discoverResults[0].PasswordRequired = false
	}
	setUILang(langChinese)
	env.settle()
	before, _ := tt.Find(title)
	if err := tt.Click("管理关注与订阅"); err != nil {
		t.Fatal(err)
	}
	env.settle()
	shot(t, tt, "panda-rail-menu.png")
	if r, ok := tt.Find("加入本地订阅"); !ok || r.X+r.W > 288 || r.Y < before.Y+before.H+20 {
		t.Fatalf("menu overlaps the stream or room details: %v", r)
	}
	if err := tt.Click("取消 PandaLive 官网关注"); err != nil {
		t.Fatal(err)
	}
	env.settle()
	after, _ := tt.Find(title)
	if _, ok := tt.Find("再次点击取消官网关注"); before != after || !ok || !l.bookmarks.ids["stage"] {
		t.Fatalf("confirmation moved the content or removed the follow: %v %v", before, after)
	}
	a.liveEscape()
	env.settle()
	if l.bookmarks.menu != nil || !l.discoverOpen {
		t.Fatal("Escape did not dismiss only the save menu")
	}
	if err := tt.Click("疑似录播"); err != nil {
		t.Fatal(err)
	}
	env.settle()
	if b.resolveCount(p, "stage") != 1 {
		t.Fatal("clicking a room tag restarted playback")
	}
	l.cells[0].plan.PandaReplay = true
	env.settle()
	if tt.HasText("疑似录播") || !tt.HasText("录播") {
		t.Fatal("confirmed player replay did not override the tentative list label")
	}
}

func TestPandaSaveAcrossCardPlayerAndProfile(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a, tt, b := env.a, env.tt, env.backend
	const p = livepkg.PlatformPandaLive
	b.pandaNick = "Preview"
	b.searchResults = []livepkg.SearchRoom{{Platform: p, RoomID: "stage", Anchor: "별빛 Radio", Title: "Music", State: livepkg.StateLive, PandaRoomType: livepkg.PandaFan}}
	b.plans["pandalive:stage"] = pandaQualityPlan("1080")
	a.switchMode(modeLive)
	a.liveLoadDiscover("stage", 1)
	env.settle()
	l := a.ml
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		env.settle()
	}
	// The same accessible name is shared by the sidebar and the content.
	open := func(surface string) {
		t.Helper()
		for _, n := range tt.AccessAll() {
			if n.Name != "管理关注与订阅" || n.Bounds.X < 290 {
				continue
			}
			if surface == "profile" && n.Bounds.Y < 125 {
				continue
			}
			tt.ClickAt(n.Bounds.X+n.Bounds.W/2, n.Bounds.Y+n.Bounds.H/2)
			env.settle()
			shot(t, tt, "unified-"+surface+".png")
			if l.bookmarks.menu == nil || l.bookmarks.menu.key != pandaSaveKey(surface, "stage") {
				t.Fatalf("wrong menu on %s: %+v", surface, l.bookmarks.menu)
			}
			return
		}
		t.Fatalf("no save control on %s", surface)
	}
	open("card")
	click("加入本地订阅")
	if len(l.follows.List()) != 1 || env.lastPlayer() != nil || l.profile != nil {
		t.Fatal("card save opened the room or profile")
	}
	a.liveSelectRoom(0, p, "stage", "Music", "별빛 Radio", "", "")
	env.settle()
	cell := l.cells[0]
	player, gen := cell.pl.vp, cell.loadGen
	open("live-cell-0")
	click("移除本地订阅")
	click("再次点击移除本地订阅")
	if len(l.follows.List()) != 0 || cell.channelID != "" {
		t.Fatal("player did not remove local subscription")
	}
	a.openPandaProfile(l, "stage")
	env.settle()
	open("profile")
	click("加入本地订阅")
	if l.profile == nil || l.bookmarks.menu != nil || len(l.follows.List()) != 1 || cell.channelID != l.follows.List()[0].ID {
		t.Fatal("profile save did not update the playing room in place")
	}
	a.liveEscape()
	env.settle()
	if l.profile != nil || player == nil || player != cell.pl.vp || gen != cell.loadGen || b.resolveCount(p, "stage") != 1 {
		t.Fatal("save actions changed playback")
	}
	win := a.livePopOutCell(0)
	env.settle()
	if win == nil {
		t.Fatal("pop-out failed")
	}
	wt := ui.NewTester(win.view, 680, 420)
	wt.Frame()
	if err := wt.Click("管理关注与订阅"); err != nil {
		t.Fatal(err)
	}
	wt.Frame()
	shot(t, wt, "unified-popup.png")
	if _, ok := wt.Find("移除本地订阅"); !ok {
		t.Fatal("pop-out missed local subscription")
	}
	win.dockToMain()
	env.settle()
	if l.bookmarks.menu != nil || cell.pl.vp != player || cell.loadGen != gen {
		t.Fatal("dock kept menu or restarted playback")
	}
}

func TestMyLiveReselectFollowedRoom(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a := env.a
	a.switchMode(modeLive)
	a.liveSetLayout(liveLayout1x2)
	l := a.ml
	ch, _, err := l.follows.Add(livepkg.Channel{Platform: livepkg.PlatformHuya, RoomID: "751", Name: "关注房间", RemarkLocked: true})
	if err != nil {
		t.Fatal(err)
	}
	env.settle()
	click := func() {
		t.Helper()
		if err := env.tt.Click(ch.Name); err != nil {
			t.Fatal(err)
		}
		env.tt.Frame()
	}
	click()
	cell := l.cells[0]
	load, chat := cell.loadGen, cell.wsGen
	// The resolve callback is still queued. The next free pane must stay free.
	click()
	if !cell.loading || cell.loadGen != load || cell.wsGen != chat || l.cells[1].hasRoom() {
		t.Fatal("a second click restarted the pending request or opened a duplicate")
	}
	env.settle()
	player := cell.pl.vp
	click()
	env.settle()
	if player == nil || cell.pl.vp != player || !player.Playing() || cell.wsGen != chat || l.cells[1].hasRoom() ||
		env.backend.resolveCount(ch.Platform, ch.RoomID) != 1 {
		t.Fatal("selecting a playing room replaced its stream or chat")
	}

	a.liveToggleCellPlay(0)
	env.advance(livePauseSuspendAfter + time.Second)
	click()
	env.settle()
	if !cell.paused || !cell.pauseSuspended || cell.pl.vp != nil || l.cells[1].hasRoom() {
		t.Fatal("selecting a paused room resumed playback")
	}
	a.liveReloadCell(0)
	env.settle()
	if cell.pl.vp == nil || !cell.pl.vp.Playing() || env.backend.resolveCount(ch.Platform, ch.RoomID) != 2 {
		t.Fatal("explicit refresh did not reload the room")
	}
}

func TestMyLiveSelectRoomFollowsPaneOrWindow(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a := env.a
	a.switchMode(modeLive)
	l := a.ml
	const id = "Room7"
	a.liveSelectRoom(0, livepkg.PlatformHuya, id, "", "", "", "")
	a.liveSelectRoom(1, livepkg.PlatformDouyu, id, "", "", "", "")
	env.settle()
	first, second := l.cells[0].pl.vp, l.cells[1].pl.vp
	if first == nil || second == nil {
		t.Fatal("identical IDs on different platforms should open separate rooms")
	}
	selectSecond := func() {
		a.liveSelectRoom(l.targetPlaySlot(), livepkg.PlatformDouyu, " room7 ", "", "", "", "")
	}
	a.liveToggleMaximize(0)
	selectSecond()
	if l.focusedSlot != 1 || l.maximizedSlot != 1 || l.cells[0].pl.vp != first || l.cells[1].pl.vp != second {
		t.Fatal("selection failed to show the existing pane in maximized view")
	}
	a.liveSetLayout(liveLayout1x1)
	selectSecond()
	if l.focusedSlot != 1 || l.layout.visibleCount() < 2 || l.cells[1].pl.vp != second {
		t.Fatal("selection failed to reveal a hidden pane")
	}
	lw := a.livePopOutCell(1)
	selectSecond()
	env.settle()
	if lw.cell.pl.vp != second || !second.Playing() || l.cells[0].pl.vp != first || l.cells[1].hasRoom() {
		t.Fatal("selecting a detached room started another player")
	}
	second.(*fakeLiveVideoPlayer).setErr(io.ErrUnexpectedEOF)
	selectSecond()
	env.settle()
	if lw.cell.pl.vp == nil || lw.cell.pl.vp == second || !lw.cell.pl.vp.Playing() || l.cells[0].pl.vp != first {
		t.Fatal("a failed detached room did not retry in its own window")
	}
}

func TestMyLiveSelectOfflineRoomRetriesInPlace(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a := env.a
	a.switchMode(modeLive)
	a.liveSetLayout(liveLayout1x2)
	const p, id = livepkg.PlatformHuya, "751"
	env.backend.plans["huya:751"] = livepkg.StreamPlan{Platform: p, RoomID: id, State: livepkg.StateOffline}
	selectRoom := func() { a.liveSelectRoom(a.ml.targetPlaySlot(), p, id, "", "", "", "") }
	selectRoom()
	env.settle()
	cell := a.ml.cells[0]
	if cell.state != livepkg.StateOffline {
		t.Fatal("expected offline room")
	}
	delete(env.backend.plans, "huya:751")
	selectRoom()
	gen := cell.loadGen
	selectRoom()
	if !cell.loading || cell.loadGen != gen {
		t.Fatal("a second click should keep the retry in flight")
	}
	env.settle()
	if cell.pl.vp == nil || !cell.pl.vp.Playing() || a.ml.cells[1].hasRoom() || env.backend.resolveCount(p, id) != 2 {
		t.Fatal("offline room was not retried once in its original pane")
	}
}
