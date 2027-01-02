package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
)

func chapterTestApp(t *testing.T, chaps []dy.Chapter, at time.Duration) (*app, *slot, *ui.Tester) {
	t.Helper()
	p := stub("推荐", 2)
	s := p.list[0]
	ready(t, s)
	s.dec = &paced{}
	s.dec.done.Store(int64(at))
	s.v.Duration = 5 * time.Minute
	s.v.Chapters = chaps
	ready(t, p.list[1])
	p.list[1].v.Duration = 2 * time.Minute

	a := withRoots(&app{pages: []*page{p}})
	tt := newTester(a)
	tt.Frame()
	return a, s, tt
}

func chapterRadioStates(tt *ui.Tester) map[string]bool {
	checked := map[string]bool{}
	for _, node := range tt.AccessAll() {
		if node.Role == ui.RoleMenuItemRadio {
			checked[node.Name] = node.Checked
		}
	}
	return checked
}

func findAccessNode(tt *ui.Tester, name string) (ui.AccessInfo, bool) {
	for _, node := range tt.AccessAll() {
		if node.Name == name {
			return node, true
		}
	}
	return ui.AccessInfo{}, false
}

func TestDouyinNoChaptersHidesButtonAndShortcut(t *testing.T) {
	t.Parallel()
	a, _, tt := chapterTestApp(t, nil, 15*time.Second)

	if _, ok := tt.Find("章节要点"); ok {
		t.Fatalf("chapters button should not show when video has no chapters; texts=%q", tt.Texts())
	}
	if _, ok := tt.Find("下一章"); ok {
		t.Fatalf("next chapter button should not show when video has no chapters; texts=%q", tt.Texts())
	}
	tt.Key(0, ui.KeyO)
	tt.Frame()
	if a.chaptersOpen {
		t.Fatal("KeyO should not open chapters menu when video has no chapters")
	}
}

func TestDouyinChaptersListHighlightSeekAndClose(t *testing.T) {
	t.Parallel()
	chaps := []dy.Chapter{
		{At: 0, Title: "片头引入"},
		{At: 35 * time.Second, Title: "核心演示与细节"},
		{At: 2 * time.Minute, Title: "总结与问答"},
	}
	a, s, tt := chapterTestApp(t, chaps, 45*time.Second)

	// Unified split pill shows active "第N章" and enabled "下一章".
	if _, ok := tt.Find("章节要点"); !ok {
		t.Fatalf("missing chapters button; texts=%q", tt.Texts())
	}
	if !tt.HasText("第2章") {
		t.Fatalf("expected active chapter pill text, got %q", tt.Texts())
	}
	if nextNode, ok := findAccessNode(tt, "下一章"); !ok || nextNode.Disabled {
		t.Fatalf("expected enabled 下一章 button, got ok=%v node=%+v", ok, nextNode)
	}

	if err := tt.Click("章节要点"); err != nil {
		t.Fatalf("click chapters button: %v", err)
	}
	tt.Frame()
	if !a.chaptersOpen {
		t.Fatal("clicking chapters button did not open menu")
	}
	if !tt.HasText("章节要点") || !tt.HasText("共 3 章") {
		t.Fatalf("chapter list header missing: %q", tt.Texts())
	}
	if _, ok := tt.Find("关闭章节列表"); !ok {
		t.Fatalf("missing explicit close button in header; texts=%q", tt.Texts())
	}

	// All timestamps and titles render, and only the active chapter is checked.
	checked := chapterRadioStates(tt)
	wantRows := []struct {
		ts, title string
		active    bool
	}{
		{"00:00", "片头引入", false},
		{"00:35", "核心演示与细节", true},
		{"02:00", "总结与问答", false},
	}
	for _, w := range wantRows {
		if !tt.HasText(w.ts) || !tt.HasText(w.title) {
			t.Fatalf("missing chapter row %s %s in %q", w.ts, w.title, tt.Texts())
		}
		label := w.ts + " · " + w.title
		got, ok := checked[label]
		if !ok {
			t.Fatalf("missing menuitemradio %q in %v", label, checked)
		}
		if got != w.active {
			t.Fatalf("chapter %q checked=%v, want %v", label, got, w.active)
		}
	}

	// Clicking a chapter row seeks WITHOUT closing the popover and updates active highlight live (#513).
	if err := tt.Click("02:00 · 总结与问答"); err != nil {
		t.Fatalf("click chapter 3 row: %v", err)
	}
	tt.Frame()
	if !a.chaptersOpen {
		t.Fatal("clicking a chapter row should keep chapters popover open")
	}
	if got := time.Duration(s.dec.to.Load() - 1); got != 2*time.Minute {
		t.Fatalf("seek target = %v, want 2m0s", got)
	}
	if !tt.HasText("第3章") {
		t.Fatalf("pill did not update to chapter 3: %q", tt.Texts())
	}
	checked = chapterRadioStates(tt)
	if !checked["02:00 · 总结与问答"] || checked["00:35 · 核心演示与细节"] {
		t.Fatalf("active highlight did not follow seek to chapter 3: %v", checked)
	}
	if nextNode, ok := findAccessNode(tt, "下一章"); !ok || !nextNode.Disabled {
		t.Fatalf("expected 下一章 disabled on last chapter, got ok=%v node=%+v", ok, nextNode)
	}

	// Continuous hopping: click chapter 1 directly while popover remains open.
	if err := tt.Click("00:00 · 片头引入"); err != nil {
		t.Fatalf("click chapter 1 row: %v", err)
	}
	tt.Frame()
	if !a.chaptersOpen {
		t.Fatal("continuous chapter hop should keep popover open")
	}
	if got := time.Duration(s.dec.to.Load() - 1); got != 0 {
		t.Fatalf("seek target = %v, want 0s", got)
	}
	if !tt.HasText("第1章") {
		t.Fatalf("pill did not update to chapter 1: %q", tt.Texts())
	}
	checked = chapterRadioStates(tt)
	if !checked["00:00 · 片头引入"] || checked["02:00 · 总结与问答"] {
		t.Fatalf("active highlight did not follow seek to chapter 1: %v", checked)
	}
	if nextNode, ok := findAccessNode(tt, "下一章"); !ok || nextNode.Disabled {
		t.Fatalf("expected 下一章 re-enabled on chapter 1, got ok=%v node=%+v", ok, nextNode)
	}

	// Clicking the header × button closes the popover.
	if err := tt.Click("关闭章节列表"); err != nil {
		t.Fatalf("click close chapters button: %v", err)
	}
	tt.Frame()
	if a.chaptersOpen {
		t.Fatal("clicking 关闭章节列表 did not close chapters popover")
	}
}

func TestDouyinChaptersNextButtonDirectJumpAndPreFirstChapter(t *testing.T) {
	t.Parallel()
	chaps := []dy.Chapter{
		{At: 20 * time.Second, Title: "引言"},
		{At: time.Minute, Title: "展开"},
		{At: 2 * time.Minute, Title: "收尾"},
	}
	a, s, tt := chapterTestApp(t, chaps, 5*time.Second)

	// Before chapter 1 (which starts at 20s): show "章节" cleanly.
	if !tt.HasText("章节") {
		t.Fatalf("expected fallback label 章节 before chapter 1, got %q", tt.Texts())
	}

	// Clicking 下一章 jumps straight to chapter 1 without opening the popover.
	if err := tt.Click("下一章"); err != nil {
		t.Fatalf("click 下一章 before chapter 1: %v", err)
	}
	tt.Frame()
	if a.chaptersOpen {
		t.Fatal("clicking 下一章 should not open chapters popover")
	}
	if got := time.Duration(s.dec.to.Load() - 1); got != 20*time.Second {
		t.Fatalf("seek target = %v, want 20s", got)
	}
	if !tt.HasText("第1章") {
		t.Fatalf("expected 第1章 after jump, got %q", tt.Texts())
	}

	// Clicking 下一章 again jumps to chapter 2 without opening the popover.
	if err := tt.Click("下一章"); err != nil {
		t.Fatalf("click 下一章 from chapter 1: %v", err)
	}
	tt.Frame()
	if a.chaptersOpen {
		t.Fatal("second 下一章 click should not open chapters popover")
	}
	if got := time.Duration(s.dec.to.Load() - 1); got != time.Minute {
		t.Fatalf("seek target = %v, want 1m0s", got)
	}
	if !tt.HasText("第2章") {
		t.Fatalf("expected 第2章 after jump, got %q", tt.Texts())
	}

	// Open popover, then click 下一章 -> jumps to chapter 3 WITHOUT closing the popover, and disables 下一章.
	if err := tt.Click("章节要点"); err != nil {
		t.Fatalf("open chapters popover: %v", err)
	}
	tt.Frame()
	if !a.chaptersOpen {
		t.Fatal("chapters popover did not open")
	}
	if err := tt.Click("下一章"); err != nil {
		t.Fatalf("click 下一章 with popover open: %v", err)
	}
	tt.Frame()
	if !a.chaptersOpen {
		t.Fatal("clicking 下一章 while popover is open should not close popover")
	}
	if got := time.Duration(s.dec.to.Load() - 1); got != 2*time.Minute {
		t.Fatalf("seek target = %v, want 2m0s", got)
	}
	if checked := chapterRadioStates(tt); !checked["02:00 · 收尾"] {
		t.Fatalf("active highlight did not advance to chapter 3: %v", checked)
	}
	if nextNode, ok := findAccessNode(tt, "下一章"); !ok || !nextNode.Disabled {
		t.Fatalf("expected 下一章 disabled on last chapter, got ok=%v node=%+v", ok, nextNode)
	}
}

func TestDouyinChaptersShortcutFocusAndDismissal(t *testing.T) {
	t.Parallel()
	chaps := []dy.Chapter{
		{At: 0, Title: "序幕"},
		{At: time.Minute, Title: "正片"},
	}
	a, _, tt := chapterTestApp(t, chaps, 10*time.Second)

	// Shortcut O toggles open and closed when no text input is focused.
	tt.Key(0, ui.KeyO)
	tt.Frame()
	if !a.chaptersOpen {
		t.Fatal("KeyO did not open chapters menu")
	}
	tt.Key(0, ui.KeyO)
	tt.Frame()
	if a.chaptersOpen {
		t.Fatal("second KeyO did not close chapters menu")
	}

	// Typing into the danmaku input blocks KeyO from toggling the menu.
	tt.SetSize(1400, 800)
	tt.Frame()
	tt.Frame()
	if err := tt.Click("弹幕内容"); err != nil {
		t.Fatalf("focus danmaku input: %v", err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyO)
	tt.Frame()
	if a.chaptersOpen {
		t.Fatal("KeyO should not open chapters menu while text input is focused")
	}

	// Unfocus input, open with O, then Escape closes popover without leaving theater.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	a.theater = true
	tt.Frame()
	tt.Key(0, ui.KeyO)
	tt.Frame()
	if !a.chaptersOpen {
		t.Fatal("KeyO in theater mode did not open chapters menu")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.chaptersOpen || !a.theater {
		t.Fatalf("Escape should close chapters only: chaptersOpen=%v theater=%v", a.chaptersOpen, a.theater)
	}
	a.theater = false
	tt.Frame()

	// Opening another bar menu closes chaptersOpen.
	tt.Key(0, ui.KeyO)
	tt.Frame()
	if err := tt.Click("倍速：倍速"); err != nil {
		t.Fatalf("click speed menu: %v", err)
	}
	tt.Frame()
	if a.chaptersOpen || !a.speedOpen {
		t.Fatalf("opening speed menu should close chapters: chaptersOpen=%v speedOpen=%v", a.chaptersOpen, a.speedOpen)
	}
	a.speedOpen = false
	tt.Frame()

	// Clear mode closes an open chapters menu.
	tt.Key(0, ui.KeyO)
	tt.Frame()
	tt.Key(0, ui.KeyJ)
	tt.Frame()
	if a.chaptersOpen || !a.clear {
		t.Fatalf("clear mode should close chapters: chaptersOpen=%v clear=%v", a.chaptersOpen, a.clear)
	}
	a.setClear(false)
	tt.Frame()

	// Switching videos closes chaptersOpen.
	tt.Key(0, ui.KeyO)
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if a.chaptersOpen {
		t.Fatal("switching videos should close chapters menu")
	}
}

func TestDouyinChaptersNarrowBarAndManyChaptersScroll(t *testing.T) {
	t.Parallel()
	chaps := make([]dy.Chapter, 24)
	for i := range chaps {
		chaps[i] = dy.Chapter{
			At:    time.Duration(i*10) * time.Second,
			Title: fmt.Sprintf("第%d部分 长标题用于验证滚动与裁剪行为", i+1),
		}
	}
	a, _, tt := chapterTestApp(t, chaps, 150*time.Second)

	// Open the 24-chapter menu and ensure the popup stays bounded inside the window.
	tt.Key(0, ui.KeyO)
	tt.Frame()
	if !a.chaptersOpen {
		t.Fatal("chapters menu failed to open")
	}
	head, ok := tt.Find("共 24 章")
	if !ok {
		t.Fatalf("missing chapter count header in %q", tt.Texts())
	}
	if head.Y < 0 {
		t.Fatalf("chapter popup clipped past top of window: head=%+v", head)
	}
	a.chaptersOpen = false

	// Narrow window with comments open beside the video still fits bar controls.
	a.sheet = &sheet{done: true}
	tt.SetSize(960, 620)
	tt.Frame()
	tt.Frame()
	bar, ok := tt.Find("进度")
	if !ok {
		t.Fatal("missing progress bar in narrow window")
	}
	left, right := bar.X-12, bar.X+bar.W+12
	for _, label := range []string{"暂停", "章节要点", "下一章", "网页全屏", "全屏"} {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("narrow window missing %q", label)
		}
		if r.X < left || r.X+r.W > right {
			t.Fatalf("narrow window control %q out of bounds [%.0f, %.0f]: %+v", label, left, right, r)
		}
	}
}

func TestDouyinChaptersKeepsControlsVisiblePastTimeout(t *testing.T) {
	t.Parallel()
	chaps := []dy.Chapter{
		{At: 0, Title: "片头"},
		{At: time.Minute, Title: "正片"},
	}
	a, _, tt := chapterTestApp(t, chaps, 10*time.Second)

	bar, ok := tt.Find("进度")
	if !ok {
		t.Fatal("controls should show initially")
	}
	tt.Key(0, ui.KeyO)
	tt.Frame()
	if !a.chaptersOpen {
		t.Fatal("chapters menu should open via O")
	}
	tt.Move(bar.X+bar.W/2, bar.Y-200)
	tt.Advance(controlsHideAfter + 500*time.Millisecond)
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if _, ok := tt.Find("进度"); !ok {
		t.Fatal("chapters menu open: controls bar should stay visible past timeout")
	}
}
