package app

import (
	"errors"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"douyin/internal/tvbox"
)

func TestExtLocal1311SettingsRoundTripAndSwitchUI(t *testing.T) {
	t.Parallel()
	cfgPath := filepath.Join(t.TempDir(), "settings.json")
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 16)})
	a.loadSettings(cfgPath)
	a.ext.players, a.ext.scanned = []tvbox.ExternalPlayer{{ID: "mpv", Name: "mpv", Path: "/usr/bin/mpv"}}, true

	tt := newTester(a)
	a.openSettings(settingsWatch)
	tt.Frame()

	if !tt.HasText("本地视频与 MyTV 默认外部打开、mpv 超分 / 画面增强 / 60·90·120 补帧与启动参数") {
		t.Fatalf("updated disclosure subtitle missing from settings: %q", tt.Texts())
	}
	clickScrolled(t, tt, "外部播放器高级选项（4K 超分 / 插帧）")
	tt.Frame()
	if !tt.HasText("本地视频默认使用外部播放器打开") {
		t.Fatalf("local external default setting row missing: %q", tt.Texts())
	}
	if a.ext.localDefault {
		t.Fatal("ExtLocalDefault should default to false")
	}

	clickScrolled(t, tt, "本地视频默认使用外部播放器打开开关")
	tt.Frame()
	if !a.ext.localDefault || !a.saved.ExtLocalDefault {
		t.Fatalf("after toggling on: runtime=%v saved=%v", a.ext.localDefault, a.saved.ExtLocalDefault)
	}
	flushTestSettings(t, a)

	reloadedApp := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 16)})
	reloadedApp.loadSettings(cfgPath)
	if !reloadedApp.ext.localDefault {
		t.Fatal("ExtLocalDefault=true did not survive settings reload")
	}

	// Toggle back off and verify round-trip to false.
	clickScrolled(t, tt, "本地视频默认使用外部播放器打开开关")
	tt.Frame()
	if a.ext.localDefault || a.saved.ExtLocalDefault {
		t.Fatalf("after toggling off: runtime=%v saved=%v", a.ext.localDefault, a.saved.ExtLocalDefault)
	}
	flushTestSettings(t, a)

	reloadedOff := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 16)})
	reloadedOff.loadSettings(cfgPath)
	if reloadedOff.ext.localDefault {
		t.Fatal("ExtLocalDefault=false did not survive settings reload")
	}
}

func TestExtLocal1311CardAndStartBrowseLaunchExternalDirectly(t *testing.T) {
	t.Parallel()
	type launchCall struct {
		player tvbox.ExternalPlayer
		path   string
		args   []string
	}

	t.Run("mpv_with_enhance_and_start_browse", func(t *testing.T) {
		a, home := localApp(t)
		dir := filepath.Join(home, "v")
		writeVideos(t, dir, "alpha.mp4", "beta.mkv")
		a.addLocalFolders([]string{dir})

		a.ext.localDefault = true
		a.ext.players, a.ext.scanned = []tvbox.ExternalPlayer{
			{ID: "mpv", Name: "mpv", Path: "/usr/bin/mpv"},
		}, true
		a.ext.enhance = extEnhance{Upscale: "hq", Picture: "vivid", Interp: "60"}
		a.ext.args = "--fullscreen"

		var calls []launchCall
		a.ext.launch = func(pl tvbox.ExternalPlayer, path string, args []string) error {
			calls = append(calls, launchCall{player: pl, path: path, args: slices.Clone(args)})
			return nil
		}

		tt := newTester(a)
		tt.Frame()
		openLocal(t, a, tt, 2)
		p := a.lv.page
		second := p.list[1]
		secondPath := localVideoPath(second.v)
		firstPath := localVideoPath(p.list[0].v)

		// Click second video card directly.
		if err := tt.Click(second.v.Desc); err != nil {
			t.Fatalf("click local card: %v", err)
		}
		tt.Frame()
		if len(calls) != 1 {
			t.Fatalf("launch calls = %d, want 1", len(calls))
		}
		if p.playing {
			t.Fatal("built-in stage opened despite ExtLocalDefault=true")
		}
		if p.idx != 1 {
			t.Fatalf("p.idx = %d, want 1", p.idx)
		}
		if calls[0].player.ID != "mpv" || calls[0].path != secondPath {
			t.Fatalf("launched %+v, want mpv with %q", calls[0], secondPath)
		}
		wantArgs := append(composeExtEnhanceArgs(runtime.GOOS, a.ext.enhance), "--fullscreen")
		if !slices.Equal(calls[0].args, wantArgs) {
			t.Fatalf("mpv args = %q, want %q", calls[0].args, wantArgs)
		}
		if got := a.lv.store.Videos[secondPath].Plays; got != 1 {
			t.Fatalf("Plays for second card = %d, want 1", got)
		}
		if got := reloaded(a).lv.store.Videos[secondPath].Plays; got != 1 {
			t.Fatalf("persisted Plays for second card = %d, want 1", got)
		}
		if !tt.HasText("已用 mpv 打开") {
			t.Fatalf("toast missing from UI: %q", tt.Texts())
		}

		// Click "开始刷播" header button: launches index 0 directly.
		if err := tt.Click("开始刷播"); err != nil {
			t.Fatalf("click 开始刷播: %v", err)
		}
		tt.Frame()
		if len(calls) != 2 {
			t.Fatalf("launch calls after 开始刷播 = %d, want 2", len(calls))
		}
		if p.playing {
			t.Fatal("开始刷播 entered built-in playback when ExtLocalDefault=true")
		}
		if p.idx != 0 || calls[1].path != firstPath {
			t.Fatalf("开始刷播 launched idx=%d path=%q, want 0 and %q", p.idx, calls[1].path, firstPath)
		}
		if got := a.lv.store.Videos[firstPath].Plays; got != 1 {
			t.Fatalf("Plays for first video = %d, want 1", got)
		}
	})

	t.Run("potplayer_and_pauses_active_builtin_player", func(t *testing.T) {
		a, home := localApp(t)
		dir := filepath.Join(home, "v")
		writeVideos(t, dir, "movie.mkv")
		a.addLocalFolders([]string{dir})

		// Simulate an active playing built-in video on the current page.
		activeSlot := &slot{v: stub("推荐", 1).list[0].v}
		fp := &fakeHGVideoPlayer{playing: true, volume: 1, speed: 1}
		activeSlot.vp = fp
		a.pages[0].list = []*slot{activeSlot}
		a.pages[0].idx = 0
		a.paused = false

		a.ext.localDefault = true
		a.ext.id = "potplayer"
		a.ext.args = "/autoplay"
		a.ext.players, a.ext.scanned = []tvbox.ExternalPlayer{
			{ID: "potplayer", Name: "PotPlayer", Path: `C:\Program Files\DAUM\PotPlayer\PotPlayerMini64.exe`},
		}, true

		var got launchCall
		a.ext.launch = func(pl tvbox.ExternalPlayer, path string, args []string) error {
			got = launchCall{player: pl, path: path, args: slices.Clone(args)}
			return nil
		}

		vs, err := a.localPager()()
		if err != nil || len(vs) != 1 {
			t.Fatalf("localPager: %v (len=%d)", err, len(vs))
		}
		a.lv.page.list = []*slot{{v: vs[0]}}
		wantPath := localVideoPath(vs[0])

		a.playLocalOrExternal(a.lv.page, 0)

		if got.player.Name != "PotPlayer" || got.path != wantPath || !slices.Equal(got.args, []string{"/autoplay"}) {
			t.Fatalf("PotPlayer launch = %+v, want path %q args [/autoplay]", got, wantPath)
		}
		if a.lv.page.playing {
			t.Fatal("local page should remain in grid mode")
		}
		if !a.paused || fp.Playing() {
			t.Fatalf("active built-in player not paused: paused=%v playing=%v", a.paused, fp.Playing())
		}
		if a.toast != "已用 PotPlayer 打开" {
			t.Fatalf("toast = %q, want %q", a.toast, "已用 PotPlayer 打开")
		}
	})
}

func TestExtLocal1311FallbackToBuiltinOnMissingOrFailedPlayer(t *testing.T) {
	t.Parallel()
	t.Run("no_player_found", func(t *testing.T) {
		a, home := localApp(t)
		dir := filepath.Join(home, "v")
		writeVideos(t, dir, "one.mp4")
		a.addLocalFolders([]string{dir})
		a.ext.localDefault = true
		a.ext.players, a.ext.scanned = nil, true

		tt := newTester(a)
		tt.Frame()
		openLocal(t, a, tt, 1)
		p := a.lv.page
		ready(t, p.list[0])

		if err := tt.Click(p.list[0].v.Desc); err != nil {
			t.Fatal(err)
		}
		tt.Frame()

		if !p.playing || p.idx != 0 {
			t.Fatalf("expected fallback to built-in play, got playing=%v idx=%d", p.playing, p.idx)
		}
		if !tt.HasText("未找到外部播放器，已回退内置播放") {
			t.Fatalf("fallback toast missing from UI: %q", tt.Texts())
		}
	})

	t.Run("launch_error", func(t *testing.T) {
		a, home := localApp(t)
		dir := filepath.Join(home, "v")
		writeVideos(t, dir, "one.mp4")
		a.addLocalFolders([]string{dir})
		a.ext.localDefault = true
		a.ext.players, a.ext.scanned = []tvbox.ExternalPlayer{
			{ID: "mpv", Name: "mpv", Path: "/usr/bin/mpv"},
		}, true
		a.ext.launch = func(tvbox.ExternalPlayer, string, []string) error {
			return errors.New("binary missing")
		}

		tt := newTester(a)
		tt.Frame()
		openLocal(t, a, tt, 1)
		p := a.lv.page
		ready(t, p.list[0])

		if err := tt.Click("开始刷播"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()

		if !p.playing || p.idx != 0 {
			t.Fatalf("expected fallback to built-in play on launch error, got playing=%v idx=%d", p.playing, p.idx)
		}
		if !tt.HasText("启动外部播放器失败，已回退内置播放：binary missing") {
			t.Fatalf("launch error fallback toast missing from UI: %q", tt.Texts())
		}
		if got := a.lv.store.Videos[localVideoPath(p.list[0].v)].Plays; got != 0 {
			t.Fatalf("failed external launch should not increment Plays directly, got %d", got)
		}
	})
}

func TestExtLocal1311ManualMidPlaybackHandoffIntactWhenDefaultOff(t *testing.T) {
	t.Parallel()
	a, home := localApp(t)
	dir := filepath.Join(home, "v")
	writeVideos(t, dir, "clip.mp4")
	a.addLocalFolders([]string{dir})
	a.ext.localDefault = false
	a.ext.players, a.ext.scanned = []tvbox.ExternalPlayer{
		{ID: "mpv", Name: "mpv", Path: "/usr/bin/mpv"},
	}, true

	directCalled := false
	a.ext.launch = func(tvbox.ExternalPlayer, string, []string) error {
		directCalled = true
		return nil
	}
	var (
		mu          sync.Mutex
		handoffURL  string
		handoffArgs []string
	)
	a.launchExternalPlayer = func(pl tvbox.ExternalPlayer, u, title string, _ map[string]string) error {
		_, args, err := tvbox.BuildExternalPlayerArgs(pl, u, title, nil)
		mu.Lock()
		handoffURL, handoffArgs = u, args
		mu.Unlock()
		return err
	}

	tt := newTester(a)
	tt.Frame()
	openLocal(t, a, tt, 1)
	p := a.lv.page
	s := p.list[0]
	// Give PlayURL an HTTP URL (as macOS localFileServer produces) and a fake player.
	s.v.PlayURL = "http://127.0.0.1:41234/tok/clip.mp4"
	s.vp = &fakeHGVideoPlayer{playing: true, volume: 1, speed: 1}
	s.resume = 18 * time.Second

	if err := tt.Click(s.v.Desc); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if directCalled {
		t.Fatal("direct external launch should not run when ExtLocalDefault=false")
	}
	if !p.playing || p.idx != 0 {
		t.Fatalf("expected built-in playback when ExtLocalDefault=false, got playing=%v idx=%d", p.playing, p.idx)
	}

	a.dyHandoff()
	waitUntil(t, a, tt, "manual local handoff completed", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return handoffURL != ""
	})
	mu.Lock()
	defer mu.Unlock()
	if handoffURL != s.v.PlayURL {
		t.Fatalf("handoff URL = %q, want %q", handoffURL, s.v.PlayURL)
	}
	if !slices.Contains(handoffArgs, "--start=18") || !slices.Contains(handoffArgs, "--force-media-title=clip.mp4") {
		t.Fatalf("manual handoff args = %q", handoffArgs)
	}
	if !a.paused {
		t.Fatal("built-in local player should pause on manual handoff")
	}
}

func TestExtLocal1311BuildLocalExtCommandFormatsPlayers(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		pl        tvbox.ExternalPlayer
		path      string
		extraArgs []string
		wantBin   string
		wantArgs  []string
	}{
		{
			name:      "potplayer_path_first",
			pl:        tvbox.ExternalPlayer{ID: "potplayer", Name: "PotPlayer", Path: `C:\PotPlayer\PotPlayerMini64.exe`},
			path:      `D:\Videos\ep01.mkv`,
			extraArgs: []string{"/autoplay"},
			wantBin:   `C:\PotPlayer\PotPlayerMini64.exe`,
			wantArgs:  []string{`D:\Videos\ep01.mkv`, "/autoplay"},
		},
		{
			name:      "mpv_double_dash_before_path",
			pl:        tvbox.ExternalPlayer{ID: "mpv", Name: "mpv", Path: "/usr/bin/mpv"},
			path:      "/tmp/-weird-name.mp4",
			extraArgs: []string{"--vo=gpu-next", "--fullscreen"},
			wantBin:   "/usr/bin/mpv",
			wantArgs:  []string{"--vo=gpu-next", "--fullscreen", "--", "/tmp/-weird-name.mp4"},
		},
		{
			name:      "vlc_double_dash_before_path",
			pl:        tvbox.ExternalPlayer{ID: "vlc", Name: "VLC", Path: "/usr/bin/vlc"},
			path:      "/tmp/clip.mkv",
			extraArgs: []string{"--fullscreen"},
			wantBin:   "/usr/bin/vlc",
			wantArgs:  []string{"--fullscreen", "--", "/tmp/clip.mkv"},
		},
		{
			name:     "macos_app_bundle",
			pl:       tvbox.ExternalPlayer{ID: "iina", Name: "IINA", Path: "/Applications/IINA.app"},
			path:     "/Users/test/Movies/demo.mkv",
			wantBin:  "open",
			wantArgs: []string{"-a", "/Applications/IINA.app", "/Users/test/Movies/demo.mkv"},
		},
		{
			name:      "custom_binary",
			pl:        tvbox.ExternalPlayer{ID: tvbox.CustomPlayerID, Name: "mpvnet（自选）", Path: "/opt/myplayer"},
			path:      "/tmp/demo.mp4",
			extraArgs: []string{"--flag"},
			wantBin:   "/opt/myplayer",
			wantArgs:  []string{"--flag", "/tmp/demo.mp4"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bin, args, err := buildLocalExtCommand(tc.pl, tc.path, tc.extraArgs)
			if err != nil {
				t.Fatalf("buildLocalExtCommand error: %v", err)
			}
			if bin != tc.wantBin || !slices.Equal(args, tc.wantArgs) {
				t.Fatalf("got (%q, %q), want (%q, %q)", bin, args, tc.wantBin, tc.wantArgs)
			}
		})
	}
	if _, _, err := buildLocalExtCommand(tvbox.ExternalPlayer{}, "/tmp/a.mp4", nil); !errors.Is(err, tvbox.ErrNoExternalPlayer) {
		t.Fatalf("empty player path err = %v, want ErrNoExternalPlayer", err)
	}
	if _, _, err := buildLocalExtCommand(tvbox.ExternalPlayer{Path: "/usr/bin/mpv"}, "  ", nil); err == nil || !strings.Contains(err.Error(), "invalid") {
		t.Fatalf("empty file path err = %v", err)
	}
}
