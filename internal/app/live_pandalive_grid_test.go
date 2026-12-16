package app

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"strings"
	"testing"

	livepkg "douyin/internal/live"
	"github.com/egoist/mygo/ui"
)

func TestMyLivePandaLiveGallery(t *testing.T) {
	env := newMyLiveTestEnv(t)
	env.tt.SetSize(1266, 812)
	a, tt := env.a, env.tt
	env.backend.pandaNick = "verified"
	a.applyLaunchCLI([]string{"live", pandaLiveHome})
	env.settle()
	l := a.ml
	if a.mode != modeLive || l == nil || !l.pandaAdultOnly {
		t.Fatal("expected verified filter")
	}
	// Use local test pictures, including a broken avatar with a valid cover.
	for i := range 12 {
		id := fmt.Sprintf("live%d", i)
		cover, avatar := "cover-"+id, "avatar-"+id
		img := image.NewRGBA(image.Rect(0, 0, 160, 90))
		draw.Draw(img, img.Bounds(), &image.Uniform{color.RGBA{uint8(45 + i*11), 90, 195, 255}}, image.Point{}, draw.Src)
		l.img.m[cover] = &picture{bmp: ui.NewBitmap(img)}
		l.img.m[avatar] = &picture{bmp: platPandaLiveLogo}
		if i == 1 {
			l.img.m[avatar] = &picture{failed: true, failedURL: avatar}
		}
		l.discoverResults = append(l.discoverResults, livepkg.SearchRoom{
			Platform: livepkg.PlatformPandaLive, RoomID: id, Anchor: fmt.Sprintf("Stage %d", i+1),
			Title: "音乐现场 · 라이브", Cover: cover, Avatar: avatar, IsAdult: true, Online: int64(308 + i*57), State: livepkg.StateLive,
		})
	}
	env.settle()
	card := "Stage 1 · 音乐现场 · 라이브"
	checkGallery := func(width int) {
		t.Helper()
		tt.SetSize(width, 812)
		env.settle()
		cols := 0
		for _, node := range tt.AccessAll() {
			if !strings.HasPrefix(node.Name, "Stage ") || !strings.Contains(node.Name, " · 音乐现场") {
				continue
			}
			r := node.Bounds
			if r.Y > 200 {
				continue
			}
			if r.X < 285 || r.X+r.W > float32(width) || r.W < 190 || r.H < 100 {
				t.Fatalf("bad card at %d: %+v", width, r)
			}
			cols++
		}
		if cols < 2 || !tt.HasText("19+") {
			t.Fatalf("gallery at width %d has %d columns, text: %v", width, cols, tt.Texts())
		}
	}
	checkGallery(960)
	checkGallery(1266)
	if err := tt.Click(card); err != nil {
		t.Fatal(err)
	}
	env.settle()
	if l.cells[0].roomID != "live0" || env.lastPlayer() == nil || !l.discoverOpen {
		t.Fatal("card did not start playback with recommendations still open")
	}
	a.liveCloseCell(0)
	env.settle()
	checkGallery(1266)
	l.sidebarCollapsed = true
	env.settle()
	if err := tt.Click("刷新列表"); err != nil {
		t.Fatal(err)
	}
	env.settle()
	if len(l.discoverResults) != 0 {
		t.Fatal("gallery kept stale results")
	}
}
