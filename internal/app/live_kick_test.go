package app

import (
	"testing"

	livepkg "douyin/internal/live"
)

func TestMyLiveKickRoomPlaysHLSAndKeepsChatReadOnly(t *testing.T) {
	t.Parallel()
	env := newMyLiveTestEnv(t)
	env.a.switchMode(modeLive)
	const hls = "https://edge.example/kick/720.m3u8"
	env.backend.mu.Lock()
	env.backend.plans["kick:creator"] = livepkg.StreamPlan{
		Platform: livepkg.PlatformKick, RoomID: "creator", Anchor: "Creator", Title: "Live now",
		State: livepkg.StateLive, HlsURL: hls,
		Qualities: []livepkg.Quality{{ID: "1080p60", Label: "1080p60"}, {ID: "720p60", Label: "720p60", Active: true}},
	}
	env.backend.mu.Unlock()

	env.a.ml.rawInput = "https://kick.com/Creator"
	env.a.liveSubmitInput()
	env.settle()
	cell := env.a.ml.cells[0]
	if cell.platform != livepkg.PlatformKick || cell.roomID != "creator" {
		t.Fatalf("pasted link opened %s:%s", cell.platform, cell.roomID)
	}
	if p := env.lastPlayer(); p == nil || p.url != hls || cell.activeProto != "HLS" {
		t.Fatalf("player %+v proto %q", p, cell.activeProto)
	}
	if ch, ok := env.a.ml.isChannelSubscribed(livepkg.PlatformKick, "creator"); !ok || ch.URL != "https://kick.com/creator" {
		t.Fatalf("subscription %+v %v", ch, ok)
	}

	env.a.ml.chatOpen = true
	env.tt.Frame()
	if !env.tt.HasText("Kick 弹幕只能查看，暂不支持发送") || env.tt.HasText("去登录") {
		t.Fatalf("Kick chat hint: %v", env.tt.Texts())
	}
	if !env.tt.HasText("Kick") {
		t.Fatalf("Kick filter missing: %v", env.tt.Texts())
	}
	env.a.livePickQualityForCell(cell, livepkg.Quality{ID: "1080p60"})
	env.settle()
	env.backend.mu.Lock()
	req := env.backend.lastRequest
	env.backend.mu.Unlock()
	if req.Platform != livepkg.PlatformKick || req.QualityID != "1080p60" {
		t.Fatalf("quality request %+v", req)
	}
}
