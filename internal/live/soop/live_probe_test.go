package soop

import (
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"douyin/internal/live"
)

func TestLiveProbe(t *testing.T) {
	if os.Getenv("SOOP_LIVE") != "1" {
		t.Skip("set SOOP_LIVE=1 to run the live SOOP probe")
	}
	hc := &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{Proxy: http.ProxyFromEnvironment}}
	c := NewClient(hc)
	rooms, _, err := c.HotRooms(t.Context(), 1)
	if err != nil || len(rooms) == 0 {
		t.Fatalf("hot rooms: %v", err)
	}
	room := rooms[0]
	plan, err := c.ResolveStream(t.Context(), live.StreamRequest{Platform: live.PlatformSOOP, RoomID: room.RoomID, AutoHighest: true})
	if err != nil {
		t.Fatalf("resolve %s: %v", room.RoomID, err)
	}
	if plan.State != live.StateLive || plan.HlsURL == "" || len(plan.Qualities) < 2 {
		t.Fatalf("plan = %+v", plan)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, plan.HlsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range plan.Headers {
		req.Header.Set(key, value)
	}
	resp, err := hc.Do(req)
	if err != nil {
		t.Fatalf("hls: %v", err)
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	resp.Body.Close()
	if readErr != nil || resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "#EXTINF") {
		t.Fatalf("hls status=%d read=%v body=%q", resp.StatusCode, readErr, string(body)[:min(len(body), 200)])
	}
	t.Logf("room=%s title=%q qualities=%v hls=%s", room.RoomID, plan.Title, plan.Qualities, plan.HlsURL)

	chatCtx, chatCancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer chatCancel()
	chatErr := make(chan error, 1)
	go func() {
		chatErr <- c.ConnectDanmaku(chatCtx, room.RoomID, func(msg live.DanmakuMsg) { t.Logf("chat user=%q text=%q", msg.User, msg.Text); chatCancel() })
	}()
	select {
	case err := <-chatErr:
		if err != nil && chatCtx.Err() == nil {
			t.Logf("chat unavailable through current proxy path: %v", err)
		}
	case <-chatCtx.Done():
		t.Logf("chat probe ended with %v", chatCtx.Err())
	}
}
