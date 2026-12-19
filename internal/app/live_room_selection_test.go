package app

import (
	"io"
	"testing"
	"time"

	livepkg "douyin/internal/live"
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
