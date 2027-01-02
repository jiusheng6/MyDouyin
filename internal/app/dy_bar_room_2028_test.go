package app

import (
	"testing"
	"time"

	"douyin/internal/dy"
	"douyin/internal/hub"
)

// Beside 合集 in a window 1920 wide at 125%, the bar of a 合集's episode with
// chapters has the danmaku field, 倒序 and 清屏 on it, for which 画面, 字幕 and
// the local folders go into 更多; the chapter shows as its number (#2028).
// 清屏 takes the rail away, and brings the folder button back (#1367).
func TestBarRoom2028(t *testing.T) {
	p := stub(mixTitle+"《DA博弈》", 2)
	s := p.list[0]
	s.v = dy.Video{ID: "42", Author: "黑马观察", Desc: "《大博弈》自（人民的名义 人民的财产）火爆之后！", Duration: 612 * time.Second,
		Mix:       dy.Mix{ID: "m", Name: "《DA博弈》", Episode: 1, Updated: 34},
		Chapters:  []dy.Chapter{{Title: "开场"}, {At: 70 * time.Second, Title: "北方机械厂的困境与出路"}, {At: 270 * time.Second, Title: "谈判"}},
		Qualities: []dy.Quality{{Name: "1080P"}}, Music: dy.Music{ID: "music", Title: "原声"}}
	ready(t, s)
	s.dec = &paced{}
	s.dec.done.Store(int64(80 * time.Second))
	a := withRoots(&app{pages: []*page{p}, quality: "1080P", autoNext: true, volume: 1})
	a.ext.scanned = true
	a.hub, _ = hub.OpenLog("")
	a.sheet = &sheet{done: true, v: s.v, tab: sheetTabMix}
	f := a.sheet.feed(sheetTabMix)
	f.items, f.done = []dy.Video{s.v}, true
	tt := newTesterSized(a, 1536, 826) // 1920 by 1032 at 125%, as reported
	for range 3 {
		tt.Frame()
	}
	shotTo(t, tt, "2028-bar")

	bar, _ := tt.Find("进度")
	onBar := func(label string) bool {
		r, ok := tt.Find(label)
		return ok && r.Y > bar.Y
	}
	moved := []string{"画面：适应", "字幕：字幕", "选择本地收藏夹"}
	for _, label := range []string{"弹幕内容", "发送弹幕", "倒序", "清屏", "清晰度：1080P", "倍速：倍速"} {
		if !onBar(label) {
			t.Errorf("%s is not on the bar", label)
		}
	}
	for _, label := range moved {
		if onBar(label) {
			t.Errorf("%s is still on the bar", label)
		}
	}
	if !tt.HasText("第2章") {
		t.Errorf("the chapter is not its number alone: %q", tt.Texts())
	}
	openBarMore(t, tt)
	shotTo(t, tt, "2028-more")
	for _, label := range moved {
		if _, ok := tt.Find(label); !ok {
			t.Errorf("%s is not in 更多", label)
		}
	}
	clickAll(t, tt, "选择本地收藏夹")
	if !a.bookmarkPick.open || a.bookmarkPick.item.ID != "42" {
		t.Fatalf("the folder picker from 更多: %+v", a.bookmarkPick)
	}
	a.bookmarkPick.open, a.barMoreOpen = false, false
	tt.Advance(300 * time.Millisecond)
	tt.Frame()

	click(t, tt, "清屏")
	for range 3 {
		tt.Frame()
	}
	if !a.clear || !onBar("选择本地收藏夹") {
		t.Errorf("清屏 %v leaves no way to the local folders", a.clear)
	}
	if !onBar("清屏") || !onBar("倒序") || !onBar("弹幕内容") {
		t.Error("清屏 moves itself off the bar")
	}
	shotTo(t, tt, "2028-clear")
}

// At no width does the bar hold so much that its time is cut short, with the
// longer English labels either.
func TestBarKeepsTimeWhole2028(t *testing.T) {
	old := uiEnglish.Load()
	t.Cleanup(func() { uiEnglish.Store(old) })
	for _, en := range []bool{false, true} {
		uiEnglish.Store(en)
		for _, chapters := range []bool{false, true} {
			p := stub("推荐", 1)
			p.authorID = "author"
			v := &p.list[0].v
			v.ID, v.Duration, v.Qualities = "42", 612*time.Second, []dy.Quality{{Name: "1080P"}}
			if chapters {
				v.Chapters = []dy.Chapter{{Title: "开场"}, {At: time.Minute, Title: "谈判"}}
			}
			a := withRoots(&app{pages: []*page{p}, theater: true, quality: "1080P", paused: true})
			a.hub, _ = hub.OpenLog("")
			tt := newTesterSized(a, 1900, 600)
			whole := float32(0)
			for w := 1900; w >= 560; w -= 20 {
				tt.SetSize(w, 600)
				for range 3 {
					tt.Frame()
				}
				r, ok := tt.Find("00:00 / 10:12")
				whole = max(whole, r.W)
				if ok && r.W < whole-0.5 {
					t.Errorf("en=%v chapters=%v width=%d: the time is %v wide of %v", en, chapters, w, r.W, whole)
				}
			}
		}
	}
}
