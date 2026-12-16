package app

import (
	"strings"
	"testing"
	"time"

	"douyin/internal/dy"
	livepkg "douyin/internal/live"
)

func TestLiveDouyinAccountResetDiscardsOnlyItsOwnDrafts(t *testing.T) {
	stopped := 0
	stop := func() { stopped++ }
	cell := func(p livepkg.Platform) *liveCell {
		return &liveCell{platform: p, roomID: "656", chatDraft: "草稿", chatPasted: true, chatSending: true,
			editor:     liveOfficialEditor{cancel: stop, last: &liveCommentSubmission{id: 42}},
			submission: &liveCommentSubmission{stop: stop}}
	}
	grid, detached, other := cell(livepkg.PlatformDouyin), cell(livepkg.PlatformDouyin), cell(livepkg.PlatformPandaLive)
	l := &liveApp{dyChat: &liveWebPage{watchCancel: stop}, windows: []*liveWindow{{cell: detached}}}
	l.cells[0], l.cells[1] = grid, other
	a := &app{ml: l, liveChat: &liveRoomView{cancel: stop}, signedIn: true}
	a.resetAccount()
	if a.liveChat != nil || l.dyChat != nil || stopped != 6 {
		t.Fatalf("expected both pages, editors and submissions to close, got %d cancellations", stopped)
	}
	for _, target := range []*liveCell{grid, detached} {
		if target.submission != nil || target.chatSending || target.chatDraft != "" || target.chatPasted ||
			target.editor.last != nil || target.editor.cancel != nil || target.roomID != "656" {
			t.Fatal("account switch must drop Douyin drafts without closing the stream")
		}
	}
	if other.submission == nil || other.editor.last == nil || !other.chatSending || other.chatDraft != "草稿" || !other.chatPasted {
		t.Fatal("account switch changed a different platform")
	}
}

func TestLiveDouyinBlockedDraftsStayInComposer(t *testing.T) {
	backend := newStubLiveBackend()
	backend.canSend[livepkg.PlatformDouyin] = true
	a := &app{ml: &liveApp{svc: backend}}
	cell := &liveCell{platform: livepkg.PlatformDouyin, roomID: "656"}
	for _, tc := range []struct {
		text string
		busy bool
	}{
		{"切换账号时不得发送", true},
		{"第一行\n第二行", false},
		{strings.Repeat("好", dy.LiveCommentLimit+1), false},
	} {
		a.acctBusy, a.toast = tc.busy, ""
		cell.chatDraft, cell.chatPasted = tc.text, true
		a.liveSendDanmakuForCell(cell)
		if a.toast == "" || cell.submission != nil || cell.chatSending || cell.chatDraft != tc.text || !cell.chatPasted {
			t.Fatal("rejected input must stay editable without starting a submission")
		}
	}
}

func TestLiveDouyinNewBroadcastInvalidatesQueuedReceipt(t *testing.T) {
	backend := newStubLiveBackend()
	backend.canSend[livepkg.PlatformDouyin] = true
	a := &app{ml: &liveApp{svc: backend, modeSuspended: true}, posted: make(chan func(), 1)}
	cell := &liveCell{platform: livepkg.PlatformDouyin, roomID: "656", chatDraft: "你好"}
	a.liveUpdatePlan(cell, livepkg.StreamPlan{RealRoomID: "10"})
	a.liveSendDanmakuForCell(cell)
	select {
	case receipt := <-a.posted:
		last := cell.submission
		cell.editor.last = &liveCommentSubmission{id: 8}
		a.liveUpdatePlan(cell, livepkg.StreamPlan{RealRoomID: "10"})
		if last == nil || cell.submission != last || !cell.chatSending || cell.editor.last == nil {
			t.Fatal("refreshing the same broadcast cancelled the pending send")
		}
		cell.realRoomID = "" // same channel reopened, previous plan is still present
		cell.messages = []liveChatItem{{Key: "701", Text: "旧场次"}}
		gen := cell.wsGen
		a.liveUpdatePlan(cell, livepkg.StreamPlan{RealRoomID: "11"})
		receipt()
		if cell.chatSending || cell.submission != nil || cell.editor.last != nil || len(cell.messages) != 0 || cell.wsGen == gen || !last.finished.IsZero() {
			t.Fatal("a late receipt or chat could cross into the next broadcast")
		}
	case <-time.After(time.Second):
		t.Fatal("no simulated receipt")
	}
}
