//go:build darwin && !ios

package app

import (
	"context"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/media"
	"douyin/internal/plugin"
)

func TestWebDAVNativeAudioMenu(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg unavailable")
	}
	dir := t.TempDir()
	cmd := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=s=160x90:d=3",
		"-f", "lavfi", "-i", "anullsrc=d=3", "-map", "0:v", "-map", "1:a", "-map", "1:a",
		"-c:v", "libx264", "-c:a", "aac", "-metadata:s:a:0", "language=eng",
		"-metadata:s:a:1", "language=jpn", "-movflags", "+faststart", dir+"/film.mp4",
		"-map", "0:v", "-map", "1:a", "-c:v", "libx264", "-c:a", "aac", dir+"/single.mp4")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	live, err := media.OpenNativeWithOptions(context.Background(), srv.URL+"/film.mp4", media.StreamOptions{Client: srv.Client(), FilterAds: true}, true)
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	if _, _, err = live.WaitReady(); err != nil {
		t.Fatal(err)
	}
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	p := &pluginApp{id: "webdav"}
	pl := &pluginPlayer{pl: players{live: live}}
	a.pluginInitStreamTracks(p, pl, plugin.ResolvedStream{})
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(480).Height(240).Center().Background(pal.raised).Children(func() { a.pluginAudioMenu(c, p, pl) })
	}, 480, 240)
	tt.Frame()
	if err := tt.Click("音轨"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Advance(time.Second)
	if out := os.Getenv("AUDIO_PNG"); out != "" {
		f, err := os.Create(out)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err = png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	tracks, before := live.NativeAudioTracks()
	if len(tracks) != 2 || before == 0 {
		t.Fatal(tracks, before)
	}
	for _, track := range tracks {
		if track.TrackNum == before {
			continue
		}
		if err := tt.Click(track.Label); err != nil {
			t.Fatal(err, tt.Texts())
		}
		if _, got := live.NativeAudioTracks(); got != track.TrackNum || pl.pl.live != live {
			t.Fatalf("selected %d, want %d", got, track.TrackNum)
		}
	}
	single, err := media.OpenNative(context.Background(), srv.URL+"/single.mp4", nil, true)
	if err != nil {
		t.Fatal(err)
	}
	defer single.Close()
	if _, _, err = single.WaitReady(); err != nil {
		t.Fatal(err)
	}
	pl.pl.live = single
	pl.initNativeAudio(p)
	tt.Frame()
	if tt.HasText("音轨") {
		t.Fatal("single-track version kept the previous menu")
	}
}
