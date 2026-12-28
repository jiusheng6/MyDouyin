package app

import (
	"bytes"
	"image/png"
	"testing"

	livepkg "douyin/internal/live"
)

func TestLivePlatformLogosTransparentCorners(t *testing.T) {
	for _, tc := range []struct {
		name string
		raw  []byte
	}{
		{"plat_kick.png", platKickPNG},
		{"plat_soop.png", platSOOPPNG},
	} {
		img, err := png.Decode(bytes.NewReader(tc.raw))
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if img.Bounds().Dx() != 96 || img.Bounds().Dy() != 96 {
			t.Fatalf("%s size = %dx%d, want 96x96", tc.name, img.Bounds().Dx(), img.Bounds().Dy())
		}
		for _, point := range [][2]int{{0, 0}, {4, 4}, {95, 0}, {0, 95}, {95, 95}} {
			_, _, _, alpha := img.At(point[0], point[1]).RGBA()
			if alpha != 0 {
				t.Fatalf("%s corner %v alpha = %d, want 0", tc.name, point, alpha)
			}
		}
	}
}

func TestMyLiveSOOPRoomUsesHLSAndReadOnlyChat(t *testing.T) {
	t.Parallel()
	env := newMyLiveTestEnv(t)
	env.a.switchMode(modeLive)
	const hls = "https://live-global-cdn.sooplive.com/live.m3u8?aid=test"
	env.backend.mu.Lock()
	env.backend.plans["soop:leesh2148"] = livepkg.StreamPlan{
		Platform: livepkg.PlatformSOOP, RoomID: "leesh2148", Anchor: "Faker", Title: "T1 Faker",
		State: livepkg.StateLive, HlsURL: hls,
		Qualities: []livepkg.Quality{{ID: "hd4k", Label: "720p", Active: true}, {ID: "original", Label: "1080p"}},
	}
	env.backend.mu.Unlock()

	env.a.ml.rawInput = "https://play.sooplive.co.kr/leesh2148"
	env.a.liveSubmitInput()
	env.settle()
	cell := env.a.ml.cells[0]
	if cell.platform != livepkg.PlatformSOOP || cell.roomID != "leesh2148" {
		t.Fatalf("pasted link opened %s:%s", cell.platform, cell.roomID)
	}
	if p := env.lastPlayer(); p == nil || p.url != hls || cell.activeProto != "HLS" {
		t.Fatalf("player %+v proto %q", p, cell.activeProto)
	}
	if ch, ok := env.a.ml.isChannelSubscribed(livepkg.PlatformSOOP, "leesh2148"); !ok || ch.URL != "https://play.sooplive.com/leesh2148" {
		t.Fatalf("subscription %+v %v", ch, ok)
	}

	env.a.ml.chatOpen = true
	env.tt.Frame()
	if !env.tt.HasText("SOOP 弹幕只能查看，暂不支持发送") || env.tt.HasText("去登录") {
		t.Fatalf("SOOP chat hint: %v", env.tt.Texts())
	}
	if !env.tt.HasText("SOOP") {
		t.Fatalf("SOOP platform filter missing: %v", env.tt.Texts())
	}
	env.a.livePickQualityForCell(cell, livepkg.Quality{ID: "original"})
	env.settle()
	env.backend.mu.Lock()
	req := env.backend.lastRequest
	env.backend.mu.Unlock()
	if req.Platform != livepkg.PlatformSOOP || req.QualityID != "original" {
		t.Fatalf("quality request %+v", req)
	}
}
