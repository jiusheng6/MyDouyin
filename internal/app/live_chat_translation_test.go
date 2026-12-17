package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"douyin/internal/aisub"
	livepkg "douyin/internal/live"
)

func TestLiveChatTranslationSelection(t *testing.T) {
	m := liveChatTranslation{results: make(map[string]string)}
	items := []liveChatItem{
		{Text: "off screen"},
		{Text: " hello "},
		{Text: "hello"},
		{Text: "[SC] 안녕"},
		{Kind: liveChatGift, Text: "a rose"},
		{Kind: liveChatNotice, Text: "joined"},
		{Text: "哈哈哈"},
		{Text: "ㅋㅋㅋ"},
		{Text: "below"},
	}
	if m.next(items, 0, -1) != "" || m.next(items, 1, 7) != "안녕" {
		t.Fatal("expected only the newest translatable comment in view")
	}
	m.remember("안녕", "你好")
	if m.next(items, 1, 7) != "hello" {
		t.Fatal("older visible message starved")
	}
	m.remember("hello", "你好")
	if m.next(items, 1, 7) != "" || m.next(items, 0, 1) != "off screen" || m.next(items, 7, 10) != "below" {
		t.Fatal("duplicate requests or wrong visible range")
	}
	if items[3].Text != "[SC] 안녕" || liveChatBody(liveChatItem{Verbatim: true, Text: "[SC] test"}) != "[SC] test" {
		t.Fatal("changed original or interpreted PandaLive content as a tag")
	}
	for i := range liveMaxCellMessages {
		m.remember(fmt.Sprint(i), "")
	}
	if _, old := m.results["hello"]; old || len(m.results) != liveMaxCellMessages {
		t.Fatal("cache grew beyond the room buffer")
	}
}

type testChatModel struct {
	closed  chan struct{}
	started chan string
}

func (t *testChatModel) Close() { close(t.closed) }
func (t *testChatModel) Translate(ctx context.Context, source string) (string, error) {
	t.started <- source
	if source == "slow" {
		<-ctx.Done()
		return "", ctx.Err()
	}
	if source == "busy" {
		return "", context.Canceled
	}
	return "你好", nil
}

func TestLiveChatTranslationWorker(t *testing.T) {
	posted := make(chan func(), 2)
	post := func(fn func()) { posted <- fn }
	next := func() func() {
		t.Helper()
		select {
		case f := <-posted:
			return f
		case <-time.After(2 * time.Second):
			t.Fatal("worker stalled")
			return nil
		}
	}
	m := liveChatTranslation{dir: "local", results: map[string]string{}}
	defer m.Close()
	m.start(post, func(context.Context, string) (liveCommentModel, error) { return nil, errors.New("offline") })
	next()()
	if m.busy || !m.failed || m.loading {
		t.Fatal("model failure not surfaced")
	}
	m.Close()
	for _, cancelInFlight := range []bool{false, true} {
		model := &testChatModel{closed: make(chan struct{}), started: make(chan string, 2)}
		m.results = map[string]string{}
		m.start(post, func(context.Context, string) (liveCommentModel, error) { return model, nil })
		if !m.loading || !m.busy {
			t.Fatal("did not enter loading state")
		}
		next()()
		if m.failed || m.loading || m.busy {
			t.Fatal("model did not become ready")
		}
		m.jobs <- "busy"
		next()()
		if _, ok := m.results["busy"]; m.failed || !ok {
			t.Fatal("preempted message disabled translation or retried forever")
		}
		<-model.started
		var late func()
		if cancelInFlight {
			m.jobs <- "slow"
			select {
			case <-model.started:
			case <-time.After(2 * time.Second):
				t.Fatal("worker did not start request")
			}
		} else {
			m.jobs <- "hello"
			late = next()
		}
		m.Close()
		select {
		case <-model.closed:
		case <-time.After(2 * time.Second):
			t.Fatal("leaked model lease after drawer closed")
		}
		if late != nil {
			m.results = map[string]string{}
			late()
			if len(m.results) > 0 {
				t.Fatal("late result crossed room boundary")
			}
		}
	}
}

func TestLiveChatTranslationWindowLifetime(t *testing.T) {
	a := &app{ml: &liveApp{}, liveChatTranslate: true}
	main, detached := newLiveCell(0), newLiveCell(-1)
	a.ml.cells[0] = main
	w := a.liveNewWindow(detached)
	track := func(cell *liveCell) context.Context {
		ctx, cancel := context.WithCancel(t.Context())
		cell.chatTranslation = &liveChatTranslation{cell: cell, cancel: cancel}
		return ctx
	}
	left, right := track(main), track(detached)
	a.awayMainMin = true
	a.stopHiddenChatTranslations()
	if left.Err() == nil || right.Err() != nil || main.chatTranslation != nil {
		t.Fatal("minimizing main affected the wrong model lease")
	}
	w.awayMin = true
	a.stopHiddenChatTranslations()
	if right.Err() == nil {
		t.Fatal("minimized window kept translating")
	}
	w.awayMin = false
	right = track(detached)
	a.liveChatTranslate = false
	a.stopHiddenChatTranslations()
	if right.Err() == nil {
		t.Fatal("global switch did not release independent window")
	}
	left = track(main)
	main.clearRoom()
	if left.Err() == nil {
		t.Fatal("worker survived room change")
	}
}

func TestMyLiveChatTranslationToggle(t *testing.T) {
	if !aisub.LocalSupported() {
		t.Skip("desktop local model unavailable")
	}
	env, _, w := newPandaChatProbe(t)
	a, tt := env.a, env.tt
	a.aiSub.cfg.HyMTDir = ""
	w.push(livepkg.DanmakuMsg{User: "viewer", Text: "안녕하세요"})
	env.settle()
	const toggle = "本地翻译直播评论"
	if a.liveChatTranslate || !tt.HasText(toggle) {
		t.Fatal("local translation should be opt-in")
	}
	if err := tt.Click(toggle); err != nil {
		t.Fatal(err)
	}
	env.settle()
	if !a.current().LiveChatTranslate || !tt.HasText("选择 Hy-MT3 翻译目录") || !tt.HasText("viewer：안녕하세요") {
		t.Fatal("missing configuration should keep the original comment visible")
	}
	cell := a.ml.cells[0]
	if cell.chatTranslation == nil {
		t.Fatal("drawer has no translation state")
	}
	cell.chatTranslation.remember("안녕하세요", "你好")
	env.settle()
	if !slices.Contains(tt.Texts(), "你好") || cell.messages[0].Text != "안녕하세요" || !tt.HasText("viewer：안녕하세요") {
		t.Fatal("translation changed original comment")
	}
	a.liveChatFor(0)
	env.settle()
	if cell.chatTranslation != nil {
		t.Fatal("drawer state retained after close")
	}
	a.liveChatFor(0)
	env.settle()
	if !a.liveChatTranslate || slices.Contains(tt.Texts(), "你好") {
		t.Fatal("drawer state and preference were not kept separate")
	}
	if err := a.flushSettings(); err != nil {
		t.Fatal(err)
	}
	var restored app
	restored.loadSettings(a.settingsFile)
	if !restored.liveChatTranslate {
		t.Fatal("toggle was not saved")
	}
	a.aiSub.cfg.HyMTDir = t.TempDir()
	env.settle()
	if !tt.HasText("本地翻译不可用") || !tt.HasText("重试") || !tt.HasText("viewer：안녕하세요") {
		t.Fatal("missing model should not consume the comment")
	}
	if err := tt.Click(toggle); err != nil {
		t.Fatal(err)
	}
	env.settle()
	if a.liveChatTranslate || tt.HasText("本地翻译不可用") || slices.Contains(tt.Texts(), "译") || !tt.HasText("viewer：안녕하세요") {
		t.Fatal("could not return to original only")
	}
}
