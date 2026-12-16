package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"douyin/internal/dy"
)

func TestLiveCommentStatusAndDraft(t *testing.T) {
	for _, tc := range []struct {
		name  string
		err   error
		early bool
	}{
		{"response first", nil, false},
		{"room first", nil, true},
		{"no receipt", dy.ErrLiveCommentUnconfirmed, false},
		{"rejected", errors.New("本直播间暂时无法发言"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := stub("直播", 1)
			s := p.list[0]
			s.v.Live = &dy.Live{WebRID: "123"}
			now := time.Now()
			a := withRoots(&app{pages: []*page{p}, signedIn: true, posted: make(chan func(), 1), now: func() time.Time { return now }})
			chat := &liveRoomView{room: s.v.Live, signedIn: true, started: now, draft: "第一条", refreshChat: make(chan struct{}, 1)}
			a.me.UID, a.liveChat = "123456", chat
			msg := dy.LiveMessage{ID: 31, UserID: 123456, User: "我", Text: "第一条"}
			a.addLiveMessages(chat, s, []dy.LiveMessage{msg}, now)
			msg.ID = 32
			chat.send = func(string, bool, liveCommentRoute) (dy.LiveMessage, error) {
				if tc.err != nil {
					return dy.LiveMessage{}, tc.err
				}
				return msg, nil
			}
			tt := newTester(a)
			a.sendLiveComment(chat)
			if !chat.sending || chat.draft != "" {
				t.Fatal("the next draft isn't available immediately")
			}
			chat.draft = "第二条"
			if tc.early {
				a.addLiveMessages(chat, s, []dy.LiveMessage{msg}, now)
			}
			select {
			case finish := <-a.posted:
				finish()
			case <-time.After(time.Second):
				t.Fatal("send did not finish")
			}
			tt.Frame()
			if chat.sending || chat.draft != "第二条" {
				t.Fatalf("late completion disturbed the next draft: %q", chat.draft)
			}
			if tc.err != nil && (!tt.HasText(tc.err.Error()) || !tt.HasText("第一条")) {
				t.Fatalf("failure did not keep the previous text accessible: %v", tt.Texts())
			}
			if tc.err == dy.ErrLiveCommentUnconfirmed {
				if tt.HasText("取回原文") {
					t.Fatal("must not offer to overwrite a new draft")
				}
				chat.draft = ""
				tt.Frame()
				if err := tt.Click("取回原文"); err != nil || chat.draft != "第一条" || chat.sending {
					t.Fatalf("restore should only edit the draft: %v", err)
				}
			}
			if tc.err != nil && tc.err != dy.ErrLiveCommentUnconfirmed {
				if len(chat.refreshChat) != 0 || len(chat.messages) != 1 {
					t.Fatal("rejection changed the feed")
				}
				return
			}
			if !tc.early {
				if len(chat.refreshChat) != 1 || !chat.submission.echoed.IsZero() || len(chat.messages) != 1 {
					t.Fatal("old identical text acknowledged a new submission")
				}
				now = now.Add(16 * time.Second)
				tt.Frame()
				if tc.err == nil && !tt.HasText("未收到直播间回传") {
					t.Fatalf("missing timeout: %v", tt.Texts())
				}
			} else if len(chat.refreshChat) != 0 || !tt.HasText("已收到直播间回传") {
				t.Fatalf("missed early push: %v", tt.Texts())
			}
			a.addLiveMessages(chat, s, []dy.LiveMessage{msg, msg}, now)
			tt.Frame()
			if len(chat.messages) != 2 || chat.submission.echoed.IsZero() || chat.submission.exact != (tc.err == nil) {
				t.Fatalf("late or duplicate echo: %v, %v", chat.messages, chat.submission)
			}
		})
	}
}

func TestLiveCommentEchoDoesNotTrustNicknames(t *testing.T) {
	now := time.Now()
	last := liveCommentSubmission{started: now, id: 55, uid: 7, text: "你好"}
	last.observe(dy.LiveMessage{ID: 55, UserID: 8, User: "我", Text: last.text}, now)
	last.observe(dy.LiveMessage{ID: 56, UserID: 8, User: "我", Text: last.text}, now)
	last.observe(dy.LiveMessage{ID: 57, UserID: 7, Text: last.text, GiftCount: 1}, now)
	last.observe(dy.LiveMessage{ID: 58, UserID: 7, Text: last.text}, now.Add(time.Minute))
	if !last.echoed.IsZero() {
		t.Fatal("matched a nickname, a gift or a stale message")
	}
	last.observe(dy.LiveMessage{ID: 59, UserID: 7, Text: last.text}, now)
	if last.echoed.IsZero() || last.exact {
		t.Fatal("matching account and text must stay distinct from a receipt ID match")
	}
}

func TestLiveCommentReadinessAndRefresh(t *testing.T) {
	check := livePageReadyCheck("123", livePostComment, 0)
	if !strings.Contains(check, "document.readyState !== 'loading'") || !strings.Contains(check, "window.bdms !== null") {
		t.Fatal(check)
	}
	if !strings.Contains(livePageReadyCheck("123", livePostGift, 0), "document.readyState === 'complete'") {
		t.Fatal("comment warmup relaxed gift readiness")
	}
	refresh := make(chan struct{}, 1)
	refresh <- struct{}{}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	start := time.Now()
	if !waitLivePoll(ctx, refresh, 10*time.Second, true) || time.Since(start) < 800*time.Millisecond {
		t.Fatal("refresh ignored the floor or slept through the queued read")
	}
	refresh <- struct{}{}
	cancel()
	if waitLivePoll(ctx, refresh, 10*time.Second, false) || len(refresh) != 1 {
		t.Fatal("refresh broke cancellation or error backoff")
	}
}
