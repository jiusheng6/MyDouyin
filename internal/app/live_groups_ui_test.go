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
	for _, cancel := range []string{"取消", "Escape"} {
		click(t, tt, "新建分组")
		click(t, tt, "新建分组名称")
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
	click(t, tt, "新建分组")
	click(t, tt, "新建分组名称")
	tt.Type("赛事")
	tt.Frame()
	click(t, tt, "添加")
	if !tt.HasText("赛事") || !slices.Contains(l.follows.Groups(), "赛事") || l.groupFilter != "赛事" {
		t.Fatalf("new group was not added and selected: %q", tt.Texts())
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
	for _, action := range []string{"删除分组", "重命名分组"} {
		if _, ok := env.tt.Find(action); ok {
			t.Fatalf("全部 exposes %q", action)
		}
	}
	click(t, env.tt, "LOL")
	return env
}

func TestMyLiveGroupDeleteConfirmation(t *testing.T) {
	env := newLiveGroupTestEnv(t)
	tt, l := env.tt, env.a.ml
	click(t, tt, "删除分组")
	if _, ok := tt.Find("确认删除"); !ok || !slices.Contains(l.follows.Groups(), "LOL") {
		t.Fatalf("deletion must wait for confirmation: %q", tt.Texts())
	}
	click(t, tt, "取消")
	if _, ok := tt.Find("确认删除"); ok || l.groupFilter != "LOL" || !tt.HasText("LOL") {
		t.Fatalf("cancel must restore selected group: %q", tt.Texts())
	}
	click(t, tt, "删除分组")
	click(t, tt, "确认删除")
	if _, ok := tt.Find("删除分组"); ok || tt.HasText("LOL") || l.groupFilter != "全部" {
		t.Fatalf("deleting a group should return to 全部: %q", tt.Texts())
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
	rename := func(name, action string) {
		t.Helper()
		click(t, tt, "重命名分组")
		field, ok := tt.AccessByRole(ui.RoleTextField, "重命名分组")
		if !ok {
			t.Fatalf("missing rename field: %q", tt.Texts())
		}
		tt.ClickAt(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+field.Bounds.H/2)
		tt.Frame()
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(name)
		tt.Frame()
		if l.renameGroupValue != name {
			t.Fatalf("rename draft %q, want %q", l.renameGroupValue, name)
		}
		click(t, tt, action)
	}
	rename("临时", "取消")
	if l.groupFilter != "LOL" || !tt.HasText("LOL") || slices.Contains(l.follows.Groups(), "临时") {
		t.Fatalf("cancel persisted the rename: %q", tt.Texts())
	}
	rename("赛事", "保存")
	rooms := l.follows.List()
	if l.groupFilter != "赛事" || !tt.HasText("赛事") || tt.HasText("LOL") || len(rooms) != 1 || rooms[0].Group != "赛事" {
		t.Fatalf("rename did not move selection and subscription together: %q rooms=%+v", tt.Texts(), rooms)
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
	click(t, tt, "LOL")
	click(t, tt, "仅看开播")
	if n, total := l.liveCounts(); n != 1 || total != 2 || len(l.filteredChannels()) != 1 {
		t.Fatalf("group scope %d/%d", n, total)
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

func TestMyLiveGroupsEnglishAndOverflow(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a, tt := env.a, env.tt
	a.switchMode(modeLive)
	env.settle()
	defer setUILang(langChinese)
	setUILang(langEnglish)
	env.settle()
	if !tt.HasText("General") {
		t.Fatal("the General group and All filter need distinct labels")
	}
	for _, g := range []string{"Sports", "General", "Match day"} {
		a.liveAddCustomGroup(g)
	}
	l := a.ml
	l.groupFilter = "综合"
	env.settle()
	if l.groupFilter != "综合" {
		t.Fatal("custom picker label shadowed the General group")
	}
	l.groupFilter = "General"
	env.settle()
	if l.groupFilter != "General" {
		t.Fatal("General custom group lost after rendering")
	}
	if r, ok := tt.Find(tl("仅看开播")); !ok || r.Y > 320 {
		t.Fatalf("group overflow displaced the live list: %v", r)
	}
}
