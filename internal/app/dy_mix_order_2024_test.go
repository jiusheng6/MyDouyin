package app

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
)

// 合集 beside a video has a button for which way 连播 goes through it: back an
// episode at a time once pressed, past the page the list began at, and no
// further than the first. It is the 倒序 of the bar, and is kept (#2024).
func TestMixOrderButton2024(t *testing.T) {
	client := newDyDramaAppClient(t, func(r *http.Request) string {
		if r.URL.Path != "/aweme/v1/web/mix/aweme/" {
			return `{"status_code":0}`
		}
		from, _ := strconv.Atoi(r.URL.Query().Get("cursor"))
		var eps []string
		for n := from + 1; n <= min(from+20, 44); n++ {
			eps = append(eps, fmt.Sprintf(`{"aweme_id":"e%d","desc":"第%d集正片","mix_info":{"mix_id":"m","mix_name":"江河日上","statis":{"current_episode":%d,"updated_to_episode":44}},"video":{"play_addr":{"url_list":["https://x/aweme/v1/play/?id=e%d"]}}}`, n, n, n, n))
		}
		return fmt.Sprintf(`{"status_code":0,"has_more":%d,"cursor":%d,"aweme_list":[%s]}`, onOff(from+20 < 44, 1, 0), from+20, strings.Join(eps, ","))
	})
	open := func(episode, w int) (*app, *ui.Tester) {
		p := stub("推荐", 2)
		p.list[0].v = dy.Video{ID: fmt.Sprint("e", episode), Desc: "合集里的一集", Mix: dy.Mix{ID: "m", Name: "江河日上", Episode: episode, Updated: 44}}
		ready(t, p.list[0])
		a := withRoots(&app{c: client, pages: []*page{p}, autoNext: true, posted: make(chan func(), 64), settingsFile: t.TempDir() + "/settings.json"})
		a.openHubLog()
		a.toggleVideoSheet(p.list[0], sheetTabMix)
		return a, newTesterSized(a, w, 860)
	}
	settle := func(a *app, tt *ui.Tester) {
		t.Helper()
		drain(t, a, func() bool {
			f := a.sheet.feed(sheetTabMix)
			_, busy, _, _ := f.videos()
			return !busy && !f.prevBusy
		})
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
	}
	over := func(a *app, tt *ui.Tester) string { // the video ends
		t.Helper()
		p := a.cur()
		a.advanceAfterFrame(p, p.list[p.idx])
		for len(a.posted) > 0 { // the step, among what else was posted
			(<-a.posted)()
		}
		settle(a, tt)
		return a.cur().list[a.cur().idx].v.ID
	}

	a, tt := open(7, 1600)
	settle(a, tt)
	shotTo(t, tt, "2024-order")
	if r, ok := tt.Find("顺序播放"); !ok || r.W < 70 {
		t.Fatalf("the button does not say what it is for: %+v", r)
	}
	click(t, tt, "顺序播放")
	tt.Frame()
	if !a.reverseNext || !tt.HasText("倒序播放") {
		t.Fatalf("pressed: reverse %v, %q", a.reverseNext, tt.Texts())
	}
	shotTo(t, tt, "2024-reverse")
	for n := 6; n >= 1; n-- {
		if got, want := over(a, tt), fmt.Sprint("e", n); got != want {
			t.Fatalf("倒序 went to %s, want %s", got, want)
		}
	}
	if got := over(a, tt); got != "e1" || !tt.HasText("倒序连播已到第一个视频") {
		t.Fatalf("after the first: %s, %q", got, tt.Texts())
	}
	flushTestSettings(t, a)
	next := &app{}
	next.loadSettings(a.settingsFile)
	if !next.reverseNext {
		t.Fatal("倒序播放 not kept")
	}
	click(t, tt, "倒序播放")
	tt.Frame()
	if got := over(a, tt); got != "e2" {
		t.Fatalf("顺序 went to %s, want e2", got)
	}

	// The first episode beside 推荐's video has nothing before it.
	a, tt = open(1, 1600)
	settle(a, tt)
	a.reverseNext = true
	if got := over(a, tt); got != "e1" || !tt.HasText("倒序连播已到第一个视频") {
		t.Fatalf("first beside a feed: %s, %q", got, tt.Texts())
	}

	// With 连播 off, the press says what it takes.
	a.autoNext = false
	click(t, tt, "倒序播放")
	tt.Frame()
	if !tt.HasText("已改为顺序播放，打开「连播」后生效") {
		t.Fatalf("no word of 连播 being off: %q", tt.Texts())
	}

	// A narrow panel keeps the whole head on its line.
	a, tt = open(7, 1000)
	settle(a, tt)
	a.reverseNext = true
	tt.Frame()
	r, ok := tt.Find("倒序播放")
	end, found := tt.Find("缓存全部")
	if !ok || !found || r.X < a.pictureBounds.X+a.pictureBounds.W || r.X+r.W > end.X || end.X+end.W > 1000 {
		t.Fatalf("narrow: order %+v, download %+v, video %+v", r, end, a.pictureBounds)
	}
	shotTo(t, tt, "2024-narrow")
}
