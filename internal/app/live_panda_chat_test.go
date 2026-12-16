package app

import (
	"context"
	"strings"
	"testing"
	"time"

	livepkg "douyin/internal/live"
	"douyin/internal/live/pandalive"
)

type pandaChatWatch struct {
	ctx  context.Context
	push func(livepkg.DanmakuMsg)
}

// Scope the fake backend to one room, with a controllable chat subscription.
type pandaChatProbe struct {
	*stubLiveBackend
	room  string
	watch chan pandaChatWatch
}

func (p *pandaChatProbe) ConnectDanmaku(ctx context.Context, _ livepkg.Platform, _ string, push func(livepkg.DanmakuMsg)) error {
	select {
	case p.watch <- pandaChatWatch{ctx, push}:
		<-ctx.Done()
	case <-ctx.Done():
	}
	return ctx.Err()
}

func (p *pandaChatProbe) CanSendDanmakuTo(platform livepkg.Platform, room string) bool {
	return p.room == room && p.CanSendDanmaku(platform)
}

func (p *pandaChatProbe) SendDanmaku(ctx context.Context, platform livepkg.Platform, room, text string) (livepkg.DanmakuMsg, error) {
	_, err := p.stubLiveBackend.SendDanmaku(ctx, platform, room, text)
	return livepkg.DanmakuMsg{}, err
}

func newPandaChatProbe(t *testing.T) (*myLiveTestEnv, *pandaChatProbe, pandaChatWatch) {
	t.Helper()
	env := newMyLiveTestEnv(t)
	a, b := env.a, env.backend
	b.plans["pandalive:stage"] = pandaQualityPlan("1080")
	b.canSend[livepkg.PlatformPandaLive] = true
	a.switchMode(modeLive)
	p := &pandaChatProbe{stubLiveBackend: b, room: "stage", watch: make(chan pandaChatWatch, 1)}
	a.ml.svc = p
	a.liveOpenRoomInSlot(0, livepkg.PlatformPandaLive, "stage", "", strings.Repeat("테스트", 12), "", "")
	a.liveChatFor(0)
	env.settle()
	select {
	case w := <-p.watch:
		return env, p, w
	case <-time.After(time.Second):
		t.Fatal("missing test subscription")
		return nil, nil, pandaChatWatch{}
	}
}

func TestMyLivePandaChatSubscription(t *testing.T) {
	env, _, w := newPandaChatProbe(t)
	cell, tt := env.a.ml.cells[0], env.tt
	livepkg.NotifyDanmakuStatus(w.ctx, false, pandalive.ErrAwaitingChat)
	w.push(livepkg.DanmakuMsg{Text: "  \t"})
	env.settle()
	if cell.wsOnline || !tt.HasText("已连接服务器") || tt.HasText("已收到弹幕") || len(cell.messages) != 0 {
		t.Fatalf("gateway handshake must not count as chat: %q", cell.wsStatusTxt)
	}
	status, ok := tt.Find("已连接服务器")
	// Six CJK glyphs must fit, with space for the close button and its padding.
	if !ok || status.W < 64 || status.X+status.W+52 > 1360 {
		t.Fatalf("long host name obscured status or close button: %+v", status)
	}
	livepkg.NotifyDanmakuStatus(w.ctx, true, nil)
	env.settle()
	if !cell.wsOnline || !tt.HasText("弹幕已订阅") || !tt.HasText("已订阅，等待直播间发言…") {
		t.Fatalf("subscription with no messages: %q", cell.wsStatusTxt)
	}
	msg := livepkg.DanmakuMsg{ID: "42", Text: "안녕하세요"}
	w.push(msg)
	w.push(msg)
	msg.ID = ""
	w.push(msg)
	w.push(msg)
	env.settle()
	if !tt.HasText("已收到弹幕") || !tt.HasText(msg.Text) || len(cell.messages) != 3 || len(cell.bullets) != 3 {
		t.Fatalf("expected only the repeated ID to be dropped: drawer %d, overlay %d", len(cell.messages), len(cell.bullets))
	}
	cell.stopDanmaku()
	w.push(msg)
	env.settle()
	if cell.wsOnline || len(cell.messages) != 3 {
		t.Fatal("a stale callback restored chat")
	}
}

func TestMyLivePandaChatVerbatim(t *testing.T) {
	defer setUILang(langChinese)
	env, _, w := newPandaChatProbe(t)
	setUILang(langEnglish)
	for _, line := range []string{"暂停", "[SC] test"} {
		w.push(livepkg.DanmakuMsg{User: "viewer", Text: line})
		env.settle()
		if !env.tt.HasText("viewer：" + line) {
			t.Fatalf("ordinary chat was translated or interpreted as a paid message: %s", line)
		}
	}
}

func TestMyLivePandaChatSend(t *testing.T) {
	env, p, w := newPandaChatProbe(t)
	a, tt, l := env.a, env.tt, env.a.ml
	cell := l.cells[0]
	livepkg.NotifyDanmakuStatus(w.ctx, true, nil)
	env.settle()
	if l.canSendChat(cell) || !tt.HasText("登录 PandaLive 后可发言") {
		t.Fatal("signed-out viewer can post")
	}
	l.pandaRemote = remotePandaAccount{enabled: true, name: "viewer"}
	p.room = "another"
	cell.chatDraft = "hello"
	tt.Frame()
	a.liveSendCellDanmaku(0)
	if cell.chatSending || l.canSendChat(cell) || !tt.HasText("仅可查看，请检查服务器版本或发言权限") {
		t.Fatal("a different room's permission enabled this composer")
	}
	p.room = cell.roomID
	cell.chatDraft = strings.Repeat("好", pandalive.MaxChatRunes+1)
	a.liveSendCellDanmaku(0)
	if cell.chatSending || cell.chatDraft == "" {
		t.Fatal("invalid draft was sent or lost")
	}
	cell.chatDraft = "  hello  "
	tt.Frame()
	if _, ok := tt.Find("直播弹幕输入框"); !ok {
		t.Fatal("missing composer for authorized subscriber")
	}
	if err := tt.Click("发送"); err != nil {
		t.Fatal(err)
	}
	env.settle()
	if len(p.sentDanmaku) != 1 || p.sentDanmaku[0] != "stage:hello" || cell.chatDraft != "" || len(cell.messages) != 0 {
		t.Fatal("a successful send must wait for the room echo")
	}
	w.push(livepkg.DanmakuMsg{ID: "51", User: "viewer", Text: "hello"})
	env.settle()
	cell.chatDraft = "next"
	a.liveSendCellDanmaku(0)
	cell.wsOnline = false
	cell.chatDraft = "typing more"
	env.settle()
	a.liveSendCellDanmaku(0)
	if cell.chatSending || len(p.sentDanmaku) != 2 || cell.chatDraft != "typing more" || len(cell.messages) != 1 {
		t.Fatal("disconnect allowed a send, lost a newer draft or created a synthetic echo")
	}
	livepkg.NotifyDanmakuStatus(w.ctx, true, nil)
	env.settle()
	p.mu.Lock()
	p.sendErr = livepkg.ErrChatNoReceipt
	p.mu.Unlock()
	a.liveSendCellDanmaku(0)
	env.settle()
	if cell.chatSending || cell.chatDraft != "typing more" || len(cell.messages) != 1 || !tt.HasText("可能未发出") {
		t.Fatal("missing receipt should keep the draft, report uncertainty and avoid local echo")
	}
}
