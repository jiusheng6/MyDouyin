package app

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	livepkg "douyin/internal/live"
	"github.com/egoist/mygo/ui"
)

func TestMyLiveRecording(t *testing.T) {
	flv := []byte("FLV\x01\x01\x00\x00\x00\x09\x00\x00\x00\x00" + "\x09\x00\x00\x01\x00\x00\x00\x00\x00\x00\x00\x17\x00\x00\x00\x0c")
	ts := func(id byte) []byte { return append([]byte{0x47}, bytes.Repeat([]byte{id}, 187)...) }
	for _, proto := range []string{"FLV", "HLS"} {
		t.Run(proto, func(t *testing.T) {
			blocked := make(chan struct{})
			var polls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Referer() != "https://live.example/" || r.Header.Get("X-Test") != "live" {
					http.Error(w, "headers", 403)
					return
				}
				switch r.URL.Path {
				case "/FLV":
					w.Write(flv)
					w.Write([]byte{9, 0, 0, 5})
				case "/HLS":
					if polls.Add(1) == 1 {
						fmt.Fprint(w, "#EXTM3U\n#EXT-X-MEDIA-SEQUENCE:42\n#EXTINF:1,\na\n#EXTINF:1,\nb\n")
					} else {
						fmt.Fprint(w, "#EXTM3U\n#EXT-X-MEDIA-SEQUENCE:43\n#EXTINF:1,\nb\n#EXTINF:1,\nc\n")
					}
					return
				case "/a", "/b":
					w.Write(ts(r.URL.Path[1]))
					return
				case "/c":
					w.Write(ts('c')[:80])
				}
				w.(http.Flusher).Flush()
				close(blocked)
				<-r.Context().Done()
			}))
			defer srv.Close()
			l := newLiveApp(true)
			defer l.cancelSession()
			backend := newStubLiveBackend()
			l.svc, l.mediaClient = backend, srv.Client()
			a := &app{mode: modeLive, ml: l, posted: make(chan func(), 8), liveRecordDir: t.TempDir(), liveRecordFollow: proto == "HLS"}
			cell := l.cells[0]
			cell.platform, cell.roomID, cell.state = livepkg.PlatformBili, "42", livepkg.StateLive
			cell.activeProto, cell.activeURL, cell.paused = proto, srv.URL+"/HLS", true
			cell.plan = livepkg.StreamPlan{FlvURL: srv.URL + "/FLV", Referer: "https://live.example/", Headers: map[string]string{"X-Test": "live"}}
			backend.plans[backend.key(cell.platform, cell.roomID)] = cell.plan
			tt := ui.NewTester(func(c *ui.Context) { ui.Column(c).Fill().Children(func() { a.liveCellStage(c, l, cell, "stage") }) }, 480, 240)
			tt.Frame()
			tt.Frame()
			shot(t, tt, "idle.png")
			if err := tt.Click("开始录制"); err != nil {
				t.Fatal(err)
			}
			select {
			case <-blocked:
			case <-time.After(3 * time.Second):
				t.Fatal("stream did not start")
			}
			(<-a.posted)()
			tt.Frame()
			tt.Frame()
			shot(t, tt, "recording.png")
			if proto == "FLV" {
				if err := tt.Click("停止录制"); err != nil {
					t.Fatal(err)
				}
				(<-a.posted)()
			} else {
				cell.clearRoom()
			}
			want, ext := flv, ".flv"
			if proto == "HLS" {
				want, ext = append(ts('a'), ts('b')...), ".ts"
			}
			files, err := filepath.Glob(filepath.Join(a.liveRecordDir, "*"+ext))
			if err != nil || len(files) != 1 {
				t.Fatalf("files %v: %v", files, err)
			}
			got, err := os.ReadFile(files[0])
			if err != nil || !bytes.Equal(got, want) {
				t.Fatalf("%s recording: %d bytes, want %d: %v", proto, len(got), len(want), err)
			}
		})
	}
}

func TestMyLiveRecordingSettings(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "settings.json")
	a := &app{mode: modeLive, settingsModeGroup: modeGroupLive}
	a.loadSettings(file)
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Padding(12).Background(pal.bg).Children(func() { a.settingsBody(c) })
	}, 680, 520)
	tt.Frame()
	tt.Frame()
	shot(t, tt, "settings.png")
	if a.liveRecordFollow || a.liveRecordDir != "" {
		t.Fatal("unexpected recording defaults")
	}
	if err := tt.Click("跟随播放"); err != nil {
		t.Fatal(err)
	}
	a.liveRecordDir = dir
	flushTestSettings(t, a)
	next := &app{}
	next.loadSettings(file)
	if !next.liveRecordFollow || next.liveRecordDir != dir {
		t.Fatal("lost recording preferences")
	}
	restored := next.current()
	restored.keepLocal(settings{LiveRecordDir: "local"})
	if restored.LiveRecordDir != "local" || !restored.LiveRecordFollow {
		t.Fatal("recording folder must stay local")
	}
}
