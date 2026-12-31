package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"douyin/internal/dy"
)

// 不看 AI (#1756): 标准 picked in 设置 takes what Douyin marks out of 推荐 and
// 精选 at once, 严格 what a caption says too; an author's works keep both. It
// is kept, and 全部清空 leaves it.
func TestDyAIFilterFromSettings1756(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	fill := func(p *page) {
		p.list[0].v = dyRuleVideo("plain", nil)
		p.list[1].v = dyRuleVideo("marked", func(v *dy.Video) { v.AINotice = "作者声明：内容由 AI 生成" })
		p.list[2].v = dyRuleVideo("caption", func(v *dy.Video) { v.Desc = "开播 #AI短剧" })
	}
	feed, picks, author := stub("推荐", 3), stub("精选", 3), stub("作者", 3)
	author.authorID = "u1"
	for _, p := range []*page{feed, picks, author} {
		fill(p)
	}
	a := withRoots(&app{pages: []*page{feed}})
	a.picks = picks
	a.stacks = map[*page][]*page{picks: {picks, author}}
	a.loadSettings(file)
	tt := newTester(a)
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	a.settingsQuery = "不看 AI"
	for _, c := range []struct {
		level string
		want  string
	}{{"标准", "[plain caption]"}, {"严格", "[plain]"}} {
		tt.Frame()
		if err := tt.Click(c.level); err != nil {
			t.Fatalf("%v: %q", err, tt.Texts())
		}
		tt.Frame()
		for _, p := range []*page{feed, picks} {
			var ids []string
			for _, s := range p.list {
				ids = append(ids, s.v.ID)
			}
			if got := fmt.Sprint(ids); got != c.want {
				t.Errorf("%s: %s left %s, want %s", c.level, p.title, got, c.want)
			}
		}
	}
	if len(author.list) != 3 {
		t.Errorf("an author's works: %d left", len(author.list))
	}
	a.setDyFilter(a.dyf.rules.cleared())
	flushTestSettings(t, a)
	if b, err := os.ReadFile(file); err != nil || !strings.Contains(string(b), `"ai": "strict"`) {
		t.Fatalf("settings.json: %s, %v", b, err)
	}
	again := &app{}
	again.loadSettings(file)
	if again.dyf.rules.AI != dy.AIFilterStrict {
		t.Fatalf("reloaded %q", again.dyf.rules.AI)
	}
}

// Batches 不看 AI empties are followed by the next, up to 连续过滤暂停上限,
// where 精选 stops and says why.
func TestDyAIFilterFetchesOnThenStops1756(t *testing.T) {
	t.Parallel()
	const batch = 10
	for _, c := range []struct {
		name    string
		until   int32 // the batch with a work of a person in it, 0 for none
		fetches int32
		shown   int
	}{{"finds one", 3, 3, 1}, {"never", 0, dyDefaultSkipCap / batch, 0}} {
		var fetches atomic.Int32
		picks := &page{title: "精选", grid: true, next: func() ([]dy.Video, error) {
			n := fetches.Add(1)
			vs := make([]dy.Video, batch)
			for i := range vs {
				vs[i] = dyRuleVideo(fmt.Sprintf("v-%d-%d", n, i), func(v *dy.Video) { v.AINotice = "作者声明：内容由 AI 生成" })
			}
			if n == c.until {
				vs[batch-1].AINotice = ""
			}
			return vs, nil
		}}
		a := withRoots(&app{pages: []*page{picks}, posted: make(chan func(), 16)})
		a.picks = picks
		a.dyf.rules.AI = dy.AIFilterStandard
		a.more(picks)
		waitPosted(t, a, func() bool { return !picks.fetching && (len(picks.list) > 0 || picks.msg != "") })
		if got := fetches.Load(); got != c.fetches || len(picks.list) != c.shown {
			t.Errorf("%s: %d batches, %d shown; want %d, %d", c.name, got, len(picks.list), c.fetches, c.shown)
		}
		if stopped := strings.Contains(picks.msg, "都是 AI 作品") && a.toast == picks.msg; stopped != (c.shown == 0) {
			t.Errorf("%s: msg %q, toast %q", c.name, picks.msg, a.toast)
		}
	}
}
