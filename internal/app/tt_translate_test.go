package app

import (
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/dy"
)

func TestTikTokAutoTranslateCaptionAndComments(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	v := dy.Video{ID: "tt-1190", Desc: "Amazing sunset today", Author: "Alice"}
	s := &slot{v: v}
	p := &page{title: "For You", list: []*slot{s}, done: true}
	a := withRoots(&app{pages: []*page{p}, posted: make(chan func(), 64), settingsFile: filepath.Join(t.TempDir(), "settings.json")})
	a.loadSettings(a.settingsFile)
	if !a.ttAutoTranslate {
		t.Fatal("fresh loadSettings should default TikTok auto-translation to on")
	}
	a.switchMode(modeTikTok)
	a.pages = []*page{p}

	var mu sync.Mutex
	calls := map[string]int{}
	a.translateText = func(text, target string) (string, error) {
		mu.Lock()
		calls[target+":"+text]++
		mu.Unlock()
		return "译:" + text, nil
	}
	a.sheet = &sheet{
		v: v, total: 3, done: true,
		items: []dy.Comment{
			{ID: "c1", Author: "Bob", Text: "So cool!", Replies: 1},
			{ID: "c2", Author: "Eve", Text: "So cool!"},
			{ID: "c3", Author: "小明", Text: "中文评论无需翻译"},
		},
		threads: map[string]*thread{"c1": {open: true, done: true, items: []dy.Comment{{ID: "r1", Author: "Alice", Text: "Thanks a lot"}}}},
	}

	tt := newTester(a)
	tt.Frame()
	drainPostedUntil(t, a, 3*time.Second, func() bool { return !s.descTranslating && a.ttTrans.inFlight == 0 && len(a.ttTrans.pending) == 0 })
	tt.Frame()
	for _, want := range []string{"Amazing sunset today", "译:Amazing sunset today", "So cool!", "译:So cool!", "Thanks a lot", "译:Thanks a lot", "中文评论无需翻译", "自动翻译：开"} {
		if !tt.HasText(want) {
			t.Fatalf("expected %q to render automatically, got: %q", want, tt.Texts())
		}
	}
	countCalls := func() (n int) {
		mu.Lock()
		defer mu.Unlock()
		for _, c := range calls {
			n += c
		}
		return n
	}
	mu.Lock()
	if calls["zh-CN:So cool!"] != 1 || calls["zh-CN:中文评论无需翻译"] != 0 {
		t.Fatalf("unexpected call counts: %v", calls)
	}
	mu.Unlock()
	beforeToggle := countCalls()

	if err := tt.Click("自动翻译：开"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("自动翻译：关") || tt.HasText("译:So cool!") || tt.HasText("译:Amazing sunset today") {
		t.Fatalf("after turning auto-translate off: %q", tt.Texts())
	}
	if err := tt.Click("自动翻译：关"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("自动翻译：开") || !tt.HasText("译:So cool!") || !tt.HasText("译:Amazing sunset today") || countCalls() != beforeToggle {
		t.Fatalf("re-enabling auto-translate should restore from cache: calls=%d/%d texts=%q", countCalls(), beforeToggle, tt.Texts())
	}
}

func TestTikTokAutoTranslateBoundedConcurrencyAndCache(t *testing.T) {
	t.Parallel()
	sh := &sheet{v: dy.Video{ID: "tt-batch"}, done: true}
	for i := range 28 {
		sh.items = append(sh.items, dy.Comment{ID: fmt.Sprintf("c%d", i), Text: fmt.Sprintf("Foreign comment %d", i)})
	}
	a := &app{mode: modeTikTok, ttAutoTranslate: true, sheet: sh, posted: make(chan func(), 128)}
	var active, maxActive, totalCalls atomic.Int32
	a.translateText = func(text, target string) (string, error) {
		cur := active.Add(1)
		for prev := maxActive.Load(); cur > prev && !maxActive.CompareAndSwap(prev, cur); prev = maxActive.Load() {
		}
		totalCalls.Add(1)
		time.Sleep(5 * time.Millisecond)
		active.Add(-1)
		return "译:" + text, nil
	}
	for _, cm := range sh.items {
		a.ttEnsureAutoComment(sh, cm)
	}
	a.ttFlushCommentQueue()
	drainPostedUntil(t, a, 5*time.Second, func() bool { return a.ttTrans.inFlight == 0 && len(a.ttTrans.pending) == 0 })
	if maxActive.Load() > ttTransMaxConcurrent || totalCalls.Load() != 28 {
		t.Fatalf("maxActive=%d totalCalls=%d", maxActive.Load(), totalCalls.Load())
	}
	sh2 := &sheet{v: dy.Video{ID: "tt-batch-2"}, done: true, items: sh.items}
	a.sheet = sh2
	for _, cm := range sh2.items {
		a.ttEnsureAutoComment(sh2, cm)
	}
	a.ttFlushCommentQueue()
	if totalCalls.Load() != 28 || sh2.trans["c0"] == nil || sh2.trans["c0"].text != "译:Foreign comment 0" {
		t.Fatalf("revisit should hit cache: calls=%d c0=%+v", totalCalls.Load(), sh2.trans["c0"])
	}
}

func TestTikTokAutoTranslateSettingsPersistence(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	a := &app{}
	a.loadSettings(file)
	if !a.ttAutoTranslate {
		t.Fatal("default TikTok auto-translate should be true")
	}
	for _, want := range []bool{false, true} {
		a.setTTAutoTranslate(want)
		flushTestSettings(t, a)
		reloaded := &app{}
		reloaded.loadSettings(file)
		if reloaded.ttAutoTranslate != want {
			t.Fatalf("reloaded ttAutoTranslate = %v, want %v", reloaded.ttAutoTranslate, want)
		}
		a = reloaded
	}
}

func TestTikTokAutoTranslateFailureRetryAndCustomAIBatch(t *testing.T) {
	t.Parallel()
	srv, requests := echoTranslator(t, false)
	sh := &sheet{v: dy.Video{ID: "tt-ai"}, done: true, items: []dy.Comment{{ID: "c1", Text: "Hello TikTok"}, {ID: "c2", Text: "Awesome clip"}}}
	a := customTranslateApp(srv.URL + "/v1")
	a.mode, a.ttAutoTranslate, a.sheet = modeTikTok, true, sh

	// Two visible comments translate in a single batched custom AI request.
	for _, cm := range sh.items {
		a.ttEnsureAutoComment(sh, cm)
	}
	a.ttFlushCommentQueue()
	drainPostedUntil(t, a, 5*time.Second, func() bool { return a.ttTrans.inFlight == 0 })
	if sh.trans["c1"].text != "译:Hello TikTok" || sh.trans["c2"].text != "译:Awesome clip" || requests.Load() != 1 {
		t.Fatalf("batched AI result: c1=%+v c2=%+v reqs=%d", sh.trans["c1"], sh.trans["c2"], requests.Load())
	}

	// Background failures surface retry labels without toast spam.
	a.translateText = func(string, string) (string, error) { return "", errors.New("network down") }
	s := &slot{v: dy.Video{ID: "tt-cap", Desc: "Watch this"}}
	a.ttEnsureAutoDesc(s)
	a.ttEnsureAutoComment(sh, dy.Comment{ID: "c3", Text: "Will fail"})
	a.ttFlushCommentQueue()
	drainPostedUntil(t, a, 3*time.Second, func() bool { return !s.descTranslating && a.ttTrans.inFlight == 0 })
	if a.toast != "" || !s.descTransFailed || a.ttDescTranslateLabel(s, false) != "翻译失败，重试" ||
		!sh.trans["c3"].failed || a.ttCommentTranslateLabel(sh.trans["c3"]) != "翻译失败，重试" {
		t.Fatalf("unexpected failure state: toast=%q cap=%v cm=%+v", a.toast, s.descTransFailed, sh.trans["c3"])
	}
}
