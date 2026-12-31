package app

import (
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
	"douyin/internal/dy"
	"douyin/internal/hg"
	"douyin/internal/hub"
	"douyin/internal/plugin"
	"douyin/internal/rr"
	"douyin/internal/tvbox"
	"douyin/internal/yt"
)

func TestWatchedFrac1724(t *testing.T) {
	t.Parallel()
	const m = time.Minute
	for _, tc := range []struct {
		name  string
		it    hub.Item
		total int
		want  float32
	}{
		{"part way", hub.Item{Progress: 3 * m, Duration: 10 * m}, 0, 0.3},
		{"to its last seconds", hub.Item{Progress: 10*m - time.Second, Duration: 10 * m}, 0, 1},
		{"past its length", hub.Item{Progress: 11 * m, Duration: 10 * m}, 0, 1},
		{"watched, the place unknown", hub.Item{Duration: 10 * m}, 0, 1},
		{"watched, the length unknown", hub.Item{Progress: 3 * m}, 0, 1},
		{"a live room", hub.Item{Live: true, Progress: 3 * m}, 0, 0},
		{"an episode of unknown many", hub.Item{Episode: 3, Progress: 5 * m, Duration: 10 * m}, 0, 0.5},
		{"the 3rd of 10 episodes, half", hub.Item{Episode: 3, Progress: 5 * m, Duration: 10 * m}, 10, 0.25},
		{"the last of 10 episodes, through", hub.Item{Episode: 10, Progress: 10 * m, Duration: 10 * m}, 10, 1},
		{"past the episodes listed", hub.Item{Episode: 12, Progress: 5 * m, Duration: 10 * m}, 10, 0.95},
	} {
		if got := watchedFrac(tc.it, tc.total); math.Abs(float64(got-tc.want)) > 1e-4 {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
	for _, tc := range []struct {
		name string
		e    hg.WatchEntry
		want float32
	}{
		{"followed, never opened", hg.WatchEntry{EpisodeCount: 80}, 0},
		{"at episode 41 of 80", hg.WatchEntry{EpisodeCount: 80, EpisodeIndex: 41, Duration: 2 * m}, 41.0 / 80},
		{"watched through, now again from episode 2", hg.WatchEntry{EpisodeCount: 80, FinishedEpisodes: 80, EpisodeIndex: 2, Position: m, Duration: 2 * m}, 1},
	} {
		if got := hgWatchedFrac(tc.e, 0); math.Abs(float64(got-tc.want)) > 1e-4 {
			t.Errorf("红果 %s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

// Every mode's cards show the bar at their cover's foot, over the share of its
// width that was watched, however wide the card is; a video not watched has
// none, nor has any in 无痕模式 (#1724).
func TestCardsShowHowFarWatched1724(t *testing.T) {
	t.Parallel()
	const m = time.Minute
	img := newImages(func(string) ([]byte, error) { return nil, os.ErrNotExist }, func(func()) {})
	spec := biliGridSpecs[0]
	histFile := filepath.Join(t.TempDir(), "hist.json")
	hist, err := plugin.NewHistoryStore(histFile)
	if err != nil {
		t.Fatal(err)
	}
	hist.Put(plugin.HistoryEntry{VariantID: "half", EpisodeNum: 2, PositionSec: 300, DurationSec: 600})
	drama := newPluginApp("dramas", plugin.Manifest{ID: "dramas", Name: "剧", Group: plugin.GroupVODDrama}, nil, hist, "")
	clips := newPluginApp("clips", plugin.Manifest{ID: "clips", Name: "片", Group: plugin.GroupVideoCommunity}, nil, nil, "")
	feed := &page{title: "精选", grid: true, done: true, covers: portraitCovers, list: []*slot{
		{v: dy.Video{ID: "seen", Desc: "看过", Duration: m}}, {v: dy.Video{ID: "new", Desc: "没看过", Duration: m}}, {v: dy.Video{ID: "phone", Desc: "手机看到一半", Duration: m}},
	}}
	past := &page{title: "观看历史", grid: true, done: true, watchHistory: true, covers: portraitCovers, list: feed.list}

	inRow := func(draw func(a *app, c *ui.Context)) func(a *app, c *ui.Context) { // as the grid has a card that grows
		return func(a *app, c *ui.Context) { ui.Row(c).Children(func() { draw(a, c) }) }
	}

	for _, tc := range []struct {
		name  string
		mode  appMode
		ratio float32 // the cover's width over its height
		want  float32
		draw  func(a *app, c *ui.Context)
	}{
		{"抖音 看过", modeDouyin, feed.covers.ratio(), 1, func(a *app, c *ui.Context) { a.card(c, feed, 0, feed.list[0], ui.Element{}) }},
		{"抖音 没看过", modeDouyin, feed.covers.ratio(), 0, func(a *app, c *ui.Context) { a.card(c, feed, 1, feed.list[1], ui.Element{}) }},
		{"抖音 手机同步来的位置", modeDouyin, feed.covers.ratio(), 0.5, func(a *app, c *ui.Context) { a.card(c, feed, 2, feed.list[2], ui.Element{}) }},
		{"抖音 观看历史，位置未知", modeDouyin, feed.covers.ratio(), 0, func(a *app, c *ui.Context) { a.card(c, past, 0, past.list[0], ui.Element{}) }},
		{"抖音 观看历史，位置已知", modeDouyin, feed.covers.ratio(), 0.5, func(a *app, c *ui.Context) { a.card(c, past, 2, past.list[2], ui.Element{}) }},
		{"B站 推荐", modeBili, 16.0 / 9, 0.3, func(a *app, c *ui.Context) {
			a.biliVideoCard(c, a.bili, bili.Video{BVID: "BVpart", Title: "一"}, spec)
		}},
		{"B站 没看过", modeBili, 16.0 / 9, 0, func(a *app, c *ui.Context) {
			a.biliVideoCard(c, a.bili, bili.Video{BVID: "BVnew", Title: "一"}, spec)
		}},
		{"B站 排行榜", modeBili, 16.0 / 9, 0.3, inRow(func(a *app, c *ui.Context) {
			a.biliRankCard(c, a.bili, 0, bili.Video{BVID: "BVpart", Title: "一"}, spec)
		})},
		{"B站 观看历史", modeBili, 16.0 / 9, 0.75, inRow(func(a *app, c *ui.Context) {
			a.biliHistoryCard(c, a.bili, 0, bili.HistoryItem{Video: bili.Video{BVID: "BVx", Title: "一", Duration: 4 * m}, Progress: 3 * m}, spec)
		})},
		{"B站 观看历史，已看完", modeBili, 16.0 / 9, 1, inRow(func(a *app, c *ui.Context) {
			a.biliHistoryCard(c, a.bili, 0, bili.HistoryItem{Video: bili.Video{BVID: "BVx", Title: "一", Duration: 4 * m}, Progress: -1}, spec)
		})},
		{"B站 番剧", modeBili, 3.0 / 4, 0.5, func(a *app, c *ui.Context) {
			a.biliPGCCard(c, a.bili, bili.PGCSeason{SeasonID: 9, Title: "番"})
		}},
		{"YouTube 本机", modeYouTube, 16.0 / 9, 0.6, func(a *app, c *ui.Context) {
			a.ytVideoCard(c, a.yt, yt.Video{ID: "here", Title: "v", WatchedPercent: 90})
		}},
		{"YouTube 账号", modeYouTube, 16.0 / 9, 0.32, func(a *app, c *ui.Context) {
			a.ytVideoCard(c, a.yt, yt.Video{ID: "there", Title: "v", WatchedPercent: 32})
		}},
		{"人人 第 3 集，共 10 集", modeRenren, 2.0 / 3, 0.25, func(a *app, c *ui.Context) {
			a.rrDramaCard(c, a.rr, rr.Drama{ID: "5", Title: "剧", EpisodeTotal: 10}, nil)
		}},
		{"MyTV", modeTVBox, 2.0 / 3, 0.4, func(a *app, c *ui.Context) {
			a.tvVodCard(c, a.tv, tvbox.Vod{SiteKey: "s", ID: "1", Title: "片"}, false)
		}},
		{"MyTV 同片归并", modeTVBox, 2.0 / 3, 0.4, func(a *app, c *ui.Context) {
			a.tvMergedCard(c, a.tv, tvbox.MergedVod{Title: "片", Hits: []tvbox.Vod{{SiteKey: "z", ID: "7"}, {SiteKey: "s", ID: "1"}}})
		}},
		{"MyTV 继续观看", modeTVBox, 2.0 / 3, 0.7, func(a *app, c *ui.Context) {
			a.tvHistoryCard(c, a.tv, tvbox.HistoryEntry{SiteKey: "s", VodID: "1", Title: "片", Position: 7 * m, Duration: 10 * m})
		}},
		{"红果 账号看到第 41 集，共 80 集", modeHongguo, 3.0 / 4, 40.5 / 80, func(a *app, c *ui.Context) {
			a.hgSeriesCard(c, a.hg, hg.Series{ID: "h1", Title: "短剧", EpisodeCount: 80})
		}},
		{"插件 剧集", modeBili, 1 / 1.42, 0.5, func(a *app, c *ui.Context) {
			a.pluginPosterCard(c, drama, "k", plugin.CatalogCard{ID: "half", Title: "剧"}, 300, "", 0, nil, nil)
		}},
		{"插件 视频", modeBili, 1 / 1.42, 0.8, func(a *app, c *ui.Context) {
			a.pluginPosterCard(c, clips, "k", plugin.CatalogCard{ID: "c1", Title: "片"}, 300, "", 0, nil, nil)
		}},
	} {
		for _, hidden := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/无痕%v", tc.name, hidden), func(t *testing.T) {
				a := withRoots(&app{pages: []*page{feed}, mode: tc.mode, img: img, bili: &biliApp{img: img}, yt: &ytApp{img: img}, rr: &rrApp{img: img}, tv: &tvApp{img: img}, hg: &hgApp{img: img}})
				a.hg.auth.histBy = map[string]hg.CloudProgress{"h1": {Series: hg.Series{ID: "h1"}, EpisodeIndex: 41, Position: m, Duration: 2 * m}}
				a.hub, _ = hub.OpenLog("")
				for _, it := range []hub.Item{
					{Source: hub.Douyin, ID: "seen", Duration: m},
					{Source: hub.Douyin, ID: "phone", Progress: m / 2, Duration: m},
					{Source: hub.Bili, ID: "BVpart", Progress: 3 * m, Duration: 10 * m},
					{Source: hub.Bili, ID: biliSeasonID(9), Episode: 4, Progress: 5 * m, Duration: 10 * m},
					{Source: hub.YouTube, ID: "here", Progress: 6 * m, Duration: 10 * m},
					{Source: hub.Renren, ID: "5", Episode: 3, Progress: 5 * m, Duration: 10 * m},
					{Source: hub.TVBox, ID: tvHubEncodeID("s", "1"), Episode: 1, Progress: 4 * m, Duration: 10 * m},
					{Source: clips.hubSource(), ID: "c1", Progress: 8 * m, Duration: 10 * m},
				} {
					a.hub.Record(it)
				}
				a.incognito = hidden
				want := tc.want
				if hidden && tc.name != "B站 观看历史" && tc.name != "B站 观看历史，已看完" && tc.name != "MyTV 继续观看" { // lists of their own, which say so themselves
					want = 0
				}
				const w = 300
				var accent ui.Color
				tt := ui.NewTester(func(c *ui.Context) {
					defer lockTestView(a)()
					accent = pal.accent
					ui.Column(c).Width(w).Children(func() { tc.draw(a, c) })
				}, w, 560)
				tt.Move(w-1, 559) // off the card
				tt.Frame()
				if got := barWidth1724(tt, accent, int(w/tc.ratio)-2, w); math.Abs(float64(got-want)) > 0.03 {
					saveWatchBarShot(t, tt)
					t.Fatalf("bar over %.3f of the cover, want %.3f", got, want)
				}
				if !hidden {
					saveWatchBarShot(t, tt)
				}
			})
		}
	}
}

// barWidth1724 is the share of row y, between the cover's round corners, in
// the accent from its left on.
func barWidth1724(tt *ui.Tester, accent ui.Color, y, w int) float32 {
	const corner = 12
	img := tt.Image()
	near := func(x int) bool {
		p := img.RGBAAt(x, y)
		return math.Abs(float64(p.R)-float64(accent.R)) < 12 && math.Abs(float64(p.G)-float64(accent.G)) < 12 && math.Abs(float64(p.B)-float64(accent.B)) < 12
	}
	x := corner
	for x < w-corner && near(x) {
		x++
	}
	switch x {
	case corner:
		return 0
	case w - corner:
		return 1
	}
	return float32(x) / float32(w)
}

func saveWatchBarShot(t *testing.T, tt *ui.Tester) {
	dir := os.Getenv("MYDOUYIN_SHOTS")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, "1724-"+filepath.Base(filepath.Dir(t.Name()))+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

// 设置 → 外观与窗口 colors the bars of every mode's covers: a swatch or a
// #RRGGBB typed, kept in the settings and in a backup. What is no color changes
// nothing, and 跟随主题 is each mode's accent again (#1724).
func TestWatchBarColor1724(t *testing.T) {
	t.Parallel()
	for _, theme := range []string{"light", "dark"} {
		a := settingsApp(t, `{"theme":"`+theme+`","watchBarColor":"url(x)"}`)
		if got := a.current().WatchBarColor; got != "" {
			t.Fatalf("a damaged color loads as %q", got)
		}
		a.openSettings(settingsLook)
		tt := newTester(a)
		tt.Frame()
		is := func(want string) {
			t.Helper()
			tt.Frame()
			if got := a.current().WatchBarColor; got != want {
				t.Fatalf("color %q, want %q", got, want)
			}
		}
		tvClickScrolled(t, a, tt, "进度条颜色：绿色")
		is("#22c55e")
		tvClickScrolled(t, a, tt, "自定义进度条颜色")
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type("#FFE9")
		is("#22c55e")
		tt.Scroll(550, 400, 0, 160)
		tt.Frame()
		shotTo(t, tt, "watch-color-invalid-"+theme)
		tt.Type("A8")
		is("#ffe9a8")
		shotTo(t, tt, "watch-color-"+theme)

		data, err := a.settingsBackupJSON(time.Now())
		if err != nil {
			t.Fatal(err)
		}
		to := settingsApp(t, `{}`)
		if _, err := to.restoreSettings(data); err != nil || to.watchBarHex != "#ffe9a8" {
			t.Fatalf("restored %q: %v", to.watchBarHex, err)
		}

		const w = 300
		drawn := func(color string) float32 {
			accent := ui.Color{}
			bar := ui.NewTester(func(c *ui.Context) {
				defer lockTestView(a)()
				accent = pal.accent
				ui.Box(c).Size(w, 100).Background(ui.Hex("#888888")).Children(func() { a.watchBar(c, 0.5, pal.accent) })
			}, w, 100)
			bar.Frame()
			if color != "" {
				accent = ui.Hex(color)
			}
			return barWidth1724(bar, accent, 98, w)
		}
		if got := drawn("#ffe9a8"); math.Abs(float64(got-0.5)) > 0.03 {
			t.Fatalf("%s: the chosen color is over %.2f of the cover", theme, got)
		}
		tvClickScrolled(t, a, tt, "进度条颜色跟随主题")
		is("")
		if got := drawn(""); math.Abs(float64(got-0.5)) > 0.03 {
			t.Fatalf("%s: the accent is over %.2f of the cover", theme, got)
		}
	}
}
