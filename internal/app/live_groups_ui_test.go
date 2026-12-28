// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

package app

import (
	"slices"
	"testing"

	livepkg "douyin/internal/live"
	"github.com/egoist/mygo/ui"
)

func TestMyLiveGroupAddAndCancel(t *testing.T) {
	env := newMyLiveTestEnv(t)
	env.a.switchMode(modeLive)
	env.settle()
	tt, l := env.tt, env.a.ml
	before := l.follows.Groups()
	for _, cancel := range []string{"新建分组", "Escape"} {
		click(t, tt, "新建分组")
		tt.Frame()
		tt.Type("临时")
		tt.Frame()
		field, ok := tt.AccessByRole(ui.RoleTextField, "新建分组名称")
		if !ok || !field.Focused || l.newGroupName != "临时" {
			t.Fatalf("group input not focused or draft not accepted: %q", l.newGroupName)
		}
		if cancel == "Escape" {
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
		} else {
			click(t, tt, cancel)
		}
		if _, editing := tt.Find("新建分组名称"); editing || !slices.Equal(l.follows.Groups(), before) {
			t.Fatalf("%s did not discard group edit: %q", cancel, tt.Texts())
		}
	}
	// A name already taken keeps the draft and says why.
	click(t, tt, "新建分组")
	tt.Frame()
	for _, name := range []string{"全部", "赛事"} {
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(name)
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if taken := name == "全部"; l.addingGroup != taken || slices.Contains(l.follows.Groups(), "赛事") == taken {
			t.Fatalf("%s: editing %v, groups %q, toast %q", name, l.addingGroup, l.follows.Groups(), env.a.toast)
		}
	}
	if !tt.HasText("赛事") {
		t.Fatalf("the new group is not listed: %q", tt.Texts())
	}
}

func newLiveGroupTestEnv(t *testing.T) *myLiveTestEnv {
	t.Helper()
	env := newMyLiveTestEnv(t)
	env.a.switchMode(modeLive)
	env.settle()
	_, _, err := env.a.ml.follows.Add(livepkg.Channel{Platform: livepkg.PlatformHuya, RoomID: "660000", Name: "测试订阅", Group: "LOL"})
	if err != nil {
		t.Fatal(err)
	}
	env.tt.Frame()
	return env
}

func hoverLiveGroup(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	r, ok := tt.Find(name)
	if !ok {
		t.Fatalf("no group %q: %q", name, tt.Texts())
	}
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	tt.Frame()
}

func TestMyLiveGroupDeleteConfirmation(t *testing.T) {
	env := newLiveGroupTestEnv(t)
	tt, l := env.tt, env.a.ml
	hoverLiveGroup(t, tt, "LOL")
	click(t, tt, "删除分组")
	if _, ok := tt.Find("确认删除"); !ok || !slices.Contains(l.follows.Groups(), "LOL") {
		t.Fatalf("deletion must wait for confirmation: %q", tt.Texts())
	}
	click(t, tt, "确认删除")
	if tt.HasText("LOL") {
		t.Fatalf("the group is still listed: %q", tt.Texts())
	}
	reopened, err := livepkg.NewFollowStore(env.a.liveFollowsPath())
	if err != nil {
		t.Fatal(err)
	}
	rooms := reopened.List()
	if slices.Contains(reopened.Groups(), "LOL") || len(rooms) != 1 || rooms[0].RoomID != "660000" || rooms[0].Group != "综合" {
		t.Fatalf("after reopening: groups=%q rooms=%+v", reopened.Groups(), rooms)
	}
}

func TestMyLiveGroupRenameAndCancel(t *testing.T) {
	env := newLiveGroupTestEnv(t)
	tt, l := env.tt, env.a.ml
	l.foldGroup("LOL", true)
	rename := func(name string, key ui.Key) {
		t.Helper()
		hoverLiveGroup(t, tt, "LOL")
		click(t, tt, "重命名分组")
		tt.Frame()
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(name)
		tt.Frame()
		if l.renameGroupValue != name {
			t.Fatalf("rename draft %q, want %q", l.renameGroupValue, name)
		}
		tt.Key(0, key)
		tt.Frame()
	}
	rename("临时", ui.KeyEscape)
	if !tt.HasText("LOL") || slices.Contains(l.follows.Groups(), "临时") {
		t.Fatalf("cancel persisted the rename: %q", tt.Texts())
	}
	rename("赛事", ui.KeyEnter)
	rooms := l.follows.List()
	if !tt.HasText("赛事") || tt.HasText("LOL") || len(rooms) != 1 || rooms[0].Group != "赛事" || !slices.Equal(l.follows.CollapsedGroups(), []string{"赛事"}) {
		t.Fatalf("rename did not move the subscription and the fold together: %q rooms=%+v folded=%q", tt.Texts(), rooms, l.follows.CollapsedGroups())
	}
}

func TestMyLiveRailScopeAndWindowActions(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a, tt := env.a, env.tt
	a.switchMode(modeLive)
	env.settle()
	l := a.ml
	for _, ch := range []livepkg.Channel{
		{Platform: livepkg.PlatformBili, RoomID: "4801", Group: "LOL", Name: "Live match"},
		{Platform: livepkg.PlatformHuya, RoomID: "3600", Group: "LOL", Name: "Offline match"},
		{Platform: livepkg.PlatformDouyin, RoomID: "9201", Group: "户外", Name: "Live hike"},
	} {
		saved, _, err := l.follows.Add(ch)
		if err != nil {
			t.Fatal(err)
		}
		st := livepkg.StateLive
		if ch.Platform == livepkg.PlatformHuya {
			st = livepkg.StateOffline
		}
		l.statuses[saved.ID] = livepkg.RoomStatus{Platform: ch.Platform, RoomID: ch.RoomID, State: st}
	}
	tt.Frame()
	click(t, tt, "仅看开播")
	if n, total := l.liveCounts(); n != 2 || total != 3 || len(l.filteredChannels()) != 2 {
		t.Fatalf("every platform %d/%d", n, total)
	}
	a.liveFilterPlatform(livepkg.PlatformBili)
	if n, total := l.liveCounts(); n != 1 || total != 1 {
		t.Fatalf("platform scope %d/%d", n, total)
	}
	l.rawInput = "hike"
	if n, total := l.liveCounts(); n != 0 || total != 0 {
		t.Fatalf("query scope %d/%d", n, total)
	}
	l.rawInput = ""
	assertUnique := func() {
		t.Helper()
		env.settle()
		var pop, auth int
		for _, item := range tt.AccessAll() {
			if item.Role != ui.RoleButton {
				continue
			}
			switch item.Name {
			case "弹出副窗":
				pop++
			case "直播账号", "平台账号":
				auth++
			}
		}
		if pop != 1 || auth != 1 {
			t.Fatalf("duplicate or missing actions, pop=%d, account=%d", pop, auth)
		}
	}
	a.liveFilterPlatform("")
	assertUnique()
	a.liveFilterPlatform(livepkg.PlatformPandaLive)
	env.settle()
	l.leaveDiscover()
	assertUnique()
}

func TestMyLiveEmptyGridTargetAndSidebar(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a, tt := env.a, env.tt
	a.switchMode(modeLive)
	a.liveSetLayout(liveLayout2x2)
	a.ml.sidebarCollapsed = true
	env.settle()
	click(t, tt, "选择画面 3")
	env.settle()
	field, ok := tt.AccessByRole(ui.RoleTextField, "智能直播间输入框")
	if !ok || !field.Focused || a.ml.sidebarCollapsed || a.ml.targetPlaySlot() != 2 {
		t.Fatalf("empty target slot=%d, collapsed=%v, focused=%v", a.ml.targetPlaySlot(), a.ml.sidebarCollapsed, field.Focused)
	}
}

func TestMyLiveGroupsEnglish(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a, tt := env.a, env.tt
	a.switchMode(modeLive)
	env.settle()
	defer setUILang(langChinese)
	setUILang(langEnglish)
	env.settle()
	if !tt.HasText("General") {
		t.Fatalf("综合 reads as the All filter: %q", tt.Texts())
	}
}
