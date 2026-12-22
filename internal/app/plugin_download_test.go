package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"douyin/internal/media"
	"douyin/internal/plugin"
)

// #1141: 下载视频 on the player bar saves the 小红书 video note playing to
// Downloads/小红书-<作者>-<标题>.mp4, at the line playing, with the note's
// Referer, its backup address taken where the main one fails. Pressed
// again it says it's saved; the job outlives a restart.
func TestPluginXHSDownloadsTheVideoPlaying(t *testing.T) {
	downloads := t.TempDir()
	useDownloads(t, downloads)
	body := bytes.Repeat([]byte("mp4!"), 32<<10)
	var mu sync.Mutex
	var referers []string
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bad.mp4":
			http.Error(w, "gone", http.StatusForbidden)
		case "/ok.mp4":
			mu.Lock()
			referers = append(referers, r.Header.Get("Referer"))
			mu.Unlock()
			http.ServeContent(w, r, "ok.mp4", time.Time{}, bytes.NewReader(body))
		case "/api/sns/web/v1/feed":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"code":0,"success":true,"data":{"items":[{"note_card":{"type":"video","title":"猫咪/日常","user":{"nickname":"小明"},
				"video":{"media":{"stream":{"h264":[{"height":1080,"audio_codec":"aac","master_url":"%[1]s/bad.mp4","backup_urls":["%[1]s/ok.mp4"]}]}}}}}]}}`, srv.URL)
		default:
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"code":0,"success":true,"data":{}}`)
		}
	}))
	defer srv.Close()

	env := newPluginTestEnv(t)
	a, tt := env.a, env.tt
	a.loadDyDownloads()
	reg := a.ensurePluginRegistry()
	bundle, ok := plugin.BuiltinBundle("xhs")
	if !ok {
		t.Fatal("missing XHS seed")
	}
	if _, err := reg.Install(bundle); err != nil {
		t.Fatal(err)
	}
	inst, err := reg.NewInstance("xhs", plugin.RuntimeConfig{BaseURL: srv.URL, ProfileDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	reg.RegisterCustom(inst.Manifest(), func(plugin.Manifest, plugin.RuntimeConfig, *plugin.HistoryStore) (plugin.Instance, error) {
		return inst, nil // what the window opens is the instance on the test site
	})
	p := newPluginApp("xhs", inst.Manifest(), inst, inst.History(), "")
	a.plugins = map[string]*pluginApp{"xhs": p}
	a.mode = p.mode()
	a.openPluginStream = func(_ context.Context, url string, _ media.StreamOptions, _ bool) (players, error) {
		if strings.HasSuffix(url, "/bad.mp4") {
			return players{}, errors.New("primary unavailable")
		}
		return players{vp: newFakePluginClockVideo(time.Minute)}, nil
	}
	a.pluginOpenCardFor(p, plugin.CatalogCard{ID: "xhs:6b240001000000000000000a"})
	drainPostedUntil(t, a, 5*time.Second, func() bool {
		return p.player != nil && p.player.detailLoaded && !p.player.loading && p.player.pl.vp != nil
	})
	id := "xhs/" + p.player.currentEpisodeToken()

	press := func(label string) {
		t.Helper()
		bar, ok := tt.Find("进度")
		if !ok {
			t.Fatalf("no progress bar: %q", tt.Texts())
		}
		tt.Move(bar.X+10, bar.Y+bar.H/2)
		tt.Frame()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%s: %v; texts %q", label, err, tt.Texts())
		}
		tt.Frame()
	}
	press("下载视频")
	env.wait(t, "the download", func() bool { j := a.dl.find(platformPlugin, id); return j != nil && j.cancel == nil })
	j := a.dl.find(platformPlugin, id)
	want := filepath.Join(downloads, "小红书-小明-猫咪_日常.mp4")
	if got, err := os.ReadFile(want); err != nil || !bytes.Equal(got, body) || !j.Completed || j.Dst != want {
		t.Fatalf("saved %d bytes (%v), job %+v", len(got), err, j)
	}
	mu.Lock()
	if len(referers) == 0 || referers[0] != "https://www.xiaohongshu.com/" {
		t.Fatalf("the CDN was asked with Referer %q", referers)
	}
	mu.Unlock()

	// Saved, the button says so; pressed (under the 已存到 toast here, which
	// times out in the window), it doesn't save again.
	if !tt.HasText("视频已下载") {
		t.Fatalf("saved, the button doesn't say so: %q", tt.Texts())
	}
	a.pluginDownload(p, p.player)
	tt.Frame()
	if !tt.HasText("已下载过：下载/小红书-小明-猫咪_日常.mp4") || len(a.dl.jobs) != 1 {
		t.Fatalf("pressed once saved: %d jobs, texts %q", len(a.dl.jobs), tt.Texts())
	}
	reloaded := &app{settingsFile: a.settingsFile}
	reloaded.loadDyDownloads()
	if rj := reloaded.dl.find(platformPlugin, id); rj == nil || !rj.Completed || rj.Dst != want || rj.Series != "xhs" {
		t.Fatalf("download history after a restart: %+v", rj)
	}
}

// Two notes of one name don't overwrite each other.
func TestPluginDownloadKeepsBothOfOneName(t *testing.T) {
	downloads := t.TempDir()
	useDownloads(t, downloads)
	a := &app{}
	dst, err := pluginDownloadDst("小红书", "小明", "日常", 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := a.freeDownloadDst(dst); got != filepath.Join(downloads, "小红书-小明-日常 (2).mp4") {
		t.Fatalf("free name = %q", got)
	}
}
