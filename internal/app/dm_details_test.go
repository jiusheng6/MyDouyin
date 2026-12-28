package app

import (
	"douyin/internal/dy"
	"errors"
	"testing"
	"time"
)

func TestDMInboxPerChatBadges(t *testing.T) {
	a, notices := dmTestApp(t)
	normal := dy.Chat{ID: "a", Peer: dy.User{Name: "甲"}}
	muted := dy.Chat{ID: "b", Peer: dy.User{Name: "群"}, Muted: true, Group: true}
	pollTestDMs(t, a, normal, muted)
	normal.Msgs = []dy.Message{{Text: "hi", Time: a.clockNow().Add(time.Second)}}
	muted.Msgs = []dy.Message{{Text: "muted", Time: a.clockNow().Add(2 * time.Second)}}
	pollTestDMs(t, a, normal, muted)
	a.openDMs()
	drain(t, a, func() bool { return !a.dmFetching })
	tt := newTester(a)
	tt.Frame()
	if a.dmBadgeCount("") != 1 || a.dmBadgeCount("b") != 1 || !a.dmWatch.muted["b"] || len(*notices) != 1 || (*notices)[0].Body != "hi" {
		t.Fatalf("badges %+v notices %v", a.dmWatch.unread, *notices)
	}
	click(t, tt, "甲")
	if a.dmBadgeCount("") != 0 || a.dmBadgeCount("b") != 1 || a.dmWatch.delay != dmActiveInterval {
		t.Fatal("wrong unread markers or refresh delay")
	}
	click(t, tt, "返回私信列表")
	click(t, tt, "群")
	if len(a.dmWatch.unread) > 0 {
		t.Fatal("mute marker survived opening")
	}
}
func TestDMTextPendingAndNextDraft(t *testing.T) {
	a, _ := dmTestApp(t)
	d := &dms{draft: "第一条", chats: []dy.Chat{{ID: "conv", ShortID: 1}}}
	a.dms = d
	release := make(chan struct{})
	a.sendDM = func(dy.Chat, string) (dy.Message, error) { <-release; return dy.Message{}, errors.New("发送失败") }
	a.sendDirectMessage(d)
	tt := newTester(a)
	tt.Frame()
	if !tt.HasText("第一条") || !tt.HasText("发送中…") || len(d.chats[0].Msgs) != 0 || d.draft != "" {
		close(release)
		t.Fatalf("pending %q", tt.Texts())
	}
	click(t, tt, "私信回复内容")
	tt.Type("第二条")
	tt.Frame()
	close(release)
	waitFor(t, a, tt, func() bool { return !d.sending })
	if d.draft != "第二条" || !tt.HasText("恢复原文") || len(d.failedDrafts["conv"]) != 1 {
		t.Fatalf("lost draft %+v", d.failedDrafts)
	}
	d.draft = ""
	tt.Frame()
	click(t, tt, "恢复原文")
	if d.draft != "第一条" {
		t.Fatal("failed text unavailable")
	}
}
func TestDMGroupRowsAndWorkPreview(t *testing.T) {
	a, _ := dmTestApp(t)
	msgs := []dy.Message{{Tip: true, Text: "可查看历史消息"}, {Tip: true, Text: "可查看历史消息"}, {Text: "[视频] 海岛", Share: dy.Share{ID: "22", Title: "海岛"}}}
	a.dms = &dms{chats: []dy.Chat{{ID: "g", Group: true, Msgs: msgs}}, works: map[string]dy.Video{"22": {ID: "22", Author: "作者"}}}
	tt := newTester(a)
	tt.Frame()
	if !tt.HasText("可查看历史消息  × 2") || !tt.HasText("海岛") || !tt.HasText("作者") || len(a.dms.chats[0].Msgs) != 3 {
		t.Fatalf("rows %q", tt.Texts())
	}
	click(t, tt, "[视频] 海岛")
	if a.cur().list[0].v.ID != "22" {
		t.Fatal("wrong work")
	}
}
