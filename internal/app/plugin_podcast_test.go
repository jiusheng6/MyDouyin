package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/media"
	"douyin/internal/plugin"
)

type fakePodcastTranscriptPlugin struct {
	fakeRadioPluginInstance
	commentCalls int
}

func (f *fakePodcastTranscriptPlugin) Transcript(_ context.Context, episodeToken string) (plugin.Transcript, error) {
	return plugin.Transcript{
		VendorDeclaration: "*文稿由小宇宙自动生成",
		Segments: []plugin.TranscriptSegment{
			{StartMs: 0, EndMs: 10000, Text: "第一段开场逐字稿"},
			{StartMs: 10000, EndMs: 25000, Text: "第二段正文逐字稿"},
			{StartMs: 25000, Text: "第三段关于咖啡的逐字稿"},
		},
	}, nil
}

func (f *fakePodcastTranscriptPlugin) Comments(_ context.Context, workID, cursor, rootID, replyCursor string) (plugin.CommentsPage, error) {
	f.commentCalls++
	return plugin.CommentsPage{
		Comments: []plugin.CommentItem{{ID: "c1", Author: "听友甲", Text: "这位听众的评论内容"}},
	}, nil
}

func TestPodcastTranscriptPageLayoutAndTabs(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "Douyin", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settingsPath), 0o700); err != nil {
		t.Fatal(err)
	}

	m := plugin.Manifest{
		ID:           "podcast-test",
		Version:      "0.1.0",
		Name:         "MyPodcast",
		Label:        "小宇宙",
		Group:        plugin.GroupReadListen,
		Capabilities: []string{plugin.CapHome, plugin.CapCatalog, plugin.CapDetail, plugin.CapAudio, plugin.CapComments, plugin.CapTranscript},
		Channels:     []plugin.ChannelSpec{{ID: "home", Title: "发现", Kind: "grid"}},
	}
	card := plugin.CatalogCard{
		ID:          "ep:eid1",
		WorkID:      "ep:eid1",
		Title:       "本期聊哈利波特的改编",
		ContentKind: "podcast",
		Remarks:     "某播客 · 1:00:00",
		Playable:    true,
	}
	related := []plugin.CatalogCard{
		{ID: "ep:rel1", Title: "下期推荐单集甲", ContentKind: "podcast", PosterURL: "https://img.example/r1.jpg", Playable: true},
		{ID: "ep:rel2", Title: "下期推荐单集乙", ContentKind: "podcast", PosterURL: "https://img.example/r2.jpg", Playable: true},
	}
	inst := &fakePodcastTranscriptPlugin{}
	inst.BaseInstance = plugin.BaseInstance{M: m}
	inst.detail = plugin.WorkDetail{
		Card:                card,
		Description:         "这里是本期节目的完整 shownotes 简介正文",
		EpisodeProgressText: "1:00:00",
		CurrentEpisodeCount: 1,
		TotalEpisodeCount:   1,
		Related:             related,
		Social:              &plugin.NoteSocial{Comments: 42},
	}
	inst.episodes = []plugin.EpisodeItem{{ID: "eid1", Number: 1, Title: card.Title, Token: "ep:eid1"}}
	inst.stream = plugin.ResolvedStream{
		StreamURL:    "https://audio.example/ep1.m4a",
		URLKind:      "audio",
		ProviderID:   "audio",
		Label:        "原声音频",
		EpisodeID:    "eid1",
		EpisodeToken: "ep:eid1",
		DurationSec:  3600,
		Lines: []plugin.LineOption{{
			ID: "audio", ProviderID: "audio", Label: "原声音频", URL: "https://audio.example/ep1.m4a", URLKind: "audio",
		}},
	}

	fakeAudio := &fakeRadioAudioVideo{fakePluginClockVideo: newFakePluginClockVideo(3600 * time.Second)}
	fakeAudio.setPos(12 * time.Second)
	a := withRoots(&app{
		pages:  []*page{stub("发现", 1)},
		posted: make(chan func(), 128),
		openPluginStream: func(_ context.Context, rawURL string, _ media.StreamOptions, _ bool) (players, error) {
			fakeAudio.Play()
			return players{vp: fakeAudio}, nil
		},
	})
	a.loadSettings(settingsPath)
	reg := a.ensurePluginRegistry()
	reg.RegisterCustom(m, func(man plugin.Manifest, _ plugin.RuntimeConfig, h *plugin.HistoryStore) (plugin.Instance, error) {
		inst.Hist = h
		return inst, nil
	})
	internPluginManifest(m)
	t.Cleanup(func() {
		a.pluginsClose()
		if a.pluginReg != nil {
			_ = a.pluginReg.Close()
		}
	})

	tt := newTester(a)
	tt.SetSize(1291, 900)
	a.switchMode(pluginMode(m.ID))
	p := a.ensurePlugin(m.ID)
	a.pluginOpenCardFor(p, card)

	waitPluginCond(t, a, tt, "podcast transcript loaded", func() bool {
		return p.player != nil && p.player.transcript.loaded && p.player.pl.vp != nil
	})
	for range 3 {
		tt.Frame()
	}
	pl := p.player
	if pl.audioMainTab != 0 || pl.audioSideTab != 0 {
		t.Fatalf("default tabs = (%d, %d), want transcript and comments", pl.audioMainTab, pl.audioSideTab)
	}
	if !tt.HasText("第二段正文逐字稿") || !tt.HasText("本期聊哈利波特的改编") {
		t.Fatalf("transcript page missing transcript or title: %q", tt.Texts())
	}
	if !tt.HasText("这位听众的评论内容") {
		t.Fatalf("default comments tab did not show comments: %q", tt.Texts())
	}
	if !tt.HasText("*文稿由小宇宙自动生成") {
		t.Fatal("the transcript's source is not named")
	}
	shot(t, tt, "podcast-wide.png")
	if tt.HasText("下期推荐单集甲") {
		t.Fatal("recommendation cards leaked into the comments tab")
	}
	if tt.HasText("这里是本期节目的完整 shownotes 简介正文") {
		t.Fatal("shownotes should be behind its tab, not stacked under the transcript")
	}
	if pl.transcript.shown != 1 {
		t.Fatalf("active transcript passage = %d, want 1 at 12s", pl.transcript.shown)
	}

	// Recommended tab replaces comments in the right rail.
	if err := tt.Click("推荐"); err != nil {
		t.Fatalf("click 推荐 tab: %v", err)
	}
	for range 3 {
		tt.Frame()
	}
	if pl.audioSideTab != 1 || !tt.HasText("下期推荐单集甲") || !tt.HasText("下期推荐单集乙") {
		t.Fatalf("related tab missing cards: sideTab=%d texts=%q", pl.audioSideTab, tt.Texts())
	}
	if tt.HasText("这位听众的评论内容") {
		t.Fatal("comments stayed rendered on the recommendations tab")
	}

	// Clicking a transcript passage seeks the audio to its startMs.
	if err := tt.Click("第三段关于咖啡的逐字稿"); err != nil {
		t.Fatalf("click third transcript line: %v", err)
	}
	tt.Frame()
	if got := fakeAudio.Position(); got < 24*time.Second || got > 26*time.Second {
		t.Fatalf("seek after clicking 25s line = %v, want ~25s", got)
	}

	// Search narrows the transcript to matching passages.
	pl.transcript.query = "咖啡"
	tt.Frame()
	if !tt.HasText("第三段关于咖啡的逐字稿") || tt.HasText("第二段正文逐字稿") {
		t.Fatalf("search filter failed: %q", tt.Texts())
	}
	pl.transcript.query = ""
	tt.Frame()

	// Shownotes live behind the 简介 tab.
	if err := tt.Click("简介"); err != nil {
		t.Fatalf("click 简介 tab: %v", err)
	}
	tt.Frame()
	if !tt.HasText("这里是本期节目的完整 shownotes 简介正文") || tt.HasText("第二段正文逐字稿") {
		t.Fatalf("shownotes tab content wrong: %q", tt.Texts())
	}
	if err := tt.Click("逐字稿"); err != nil {
		t.Fatalf("click 逐字稿 tab: %v", err)
	}
	tt.Frame()

	// Narrow window floats the right rail over the transcript and can close it.
	tt.SetSize(880, 820)
	for range 3 {
		tt.Frame()
	}
	shot(t, tt, "podcast-narrow.png")
	r, ok := tt.Find("推荐")
	if !ok || r.X < 0 || r.X+r.W > 880 {
		t.Fatalf("narrow floating rail tab out of bounds: %+v ok=%v", r, ok)
	}
	if err := tt.Click("收起侧栏"); err != nil {
		t.Fatalf("close floating rail with its close button: %v", err)
	}
	for range 3 {
		tt.Frame()
	}
	if pl.drawerOpen || !tt.HasText("第二段正文逐字稿") {
		t.Fatalf("closing floating rail should keep transcript: open=%v", pl.drawerOpen)
	}
	if err := tt.Click("切换侧栏"); err != nil {
		t.Fatalf("reopen floating rail from dock: %v", err)
	}
	for range 3 {
		tt.Frame()
	}
	if !pl.drawerOpen {
		t.Fatal("dock drawer chip did not reopen the rail")
	}
}

// A failed transcript stays failed until 重试: it is not asked for again on
// every frame. The next episode opens on its transcript though the one before
// had none and fell back to 简介.
func TestPodcastTranscriptFailureAndFallback(t *testing.T) {
	inst := &failingTranscriptPlugin{err: errors.New("Error: 请先登录小宇宙")}
	m := plugin.Manifest{ID: "podcast-fail", Capabilities: []string{plugin.CapAudio, plugin.CapTranscript}}
	inst.BaseInstance = plugin.BaseInstance{M: m}
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 128)})
	pl := &pluginPlayer{card: plugin.CatalogCard{ID: "ep:1", ContentKind: "podcast"}, stream: plugin.ResolvedStream{URLKind: "audio"}}
	p := &pluginApp{id: m.ID, manifest: m, inst: inst, player: pl}
	a.plugins = map[string]*pluginApp{m.ID: p}
	tt := ui.NewTester(func(c *ui.Context) {
		if !a.pluginPodcastPlayerView(c, p, pl, 1200) {
			t.Error("not shown as a podcast")
		}
	}, 1200, 800)

	waitPluginCond(t, a, tt, "transcript error", func() bool { return tt.HasText("请先登录小宇宙") })
	for range 10 {
		for len(a.posted) > 0 {
			(<-a.posted)()
		}
		tt.Frame()
		time.Sleep(5 * time.Millisecond)
	}
	if n := inst.calls.Load(); n != 1 || !tt.HasText("请先登录小宇宙") {
		t.Fatalf("asked %d times, texts %q", n, tt.Texts())
	}

	inst.err = nil
	click(t, tt, "重试")
	waitPluginCond(t, a, tt, "empty transcript", func() bool { return pl.transcript.loaded })
	if pl.audioMainTab != 1 {
		t.Fatal("an episode without a transcript should fall back to 简介")
	}
	inst.segments = []plugin.TranscriptSegment{{Text: "下一集的逐字稿"}}
	pl.card.ID = "ep:2"
	waitPluginCond(t, a, tt, "next episode's transcript", func() bool { return pl.transcript.loaded && pl.transcript.key == "ep:2" })
	tt.Frame()
	if !tt.HasText("下一集的逐字稿") {
		t.Fatalf("next episode stayed on 简介: %q", tt.Texts())
	}
}

type failingTranscriptPlugin struct {
	fakeRadioPluginInstance
	err      error
	segments []plugin.TranscriptSegment
	calls    atomic.Int32
}

func (f *failingTranscriptPlugin) Transcript(context.Context, string) (plugin.Transcript, error) {
	f.calls.Add(1)
	return plugin.Transcript{Segments: f.segments}, f.err
}
