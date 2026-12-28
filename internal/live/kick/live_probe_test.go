package kick

import (
	"context"
	"net/http"
	"os"
	"testing"
	"time"

	"douyin/internal/live"
)

func TestLiveProbe(t *testing.T) {
	if os.Getenv("KICK_LIVE") != "1" {
		t.Skip("set KICK_LIVE=1 to run the Kick proxy probe")
	}
	room := os.Getenv("KICK_ROOM")
	if room == "" {
		room = "nonstopgaming"
	}
	c := NewClient(&http.Client{Timeout: 20 * time.Second})
	status, err := c.CheckStatus(t.Context(), room)
	if err != nil {
		t.Fatal(err)
	}
	if status.State != live.StateLive {
		t.Fatalf("%s is not live: %+v", room, status)
	}
	plan, err := c.ResolveStream(t.Context(), live.StreamRequest{Platform: live.PlatformKick, RoomID: room, AutoHighest: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Qualities) < 2 || plan.HlsURL == "" {
		t.Fatalf("playback did not expose multiple qualities: %+v", plan)
	}
	labels := make([]string, 0, len(plan.Qualities))
	for _, quality := range plan.Qualities {
		labels = append(labels, quality.Label)
	}
	t.Logf("channel=%s state=%s qualities=%v", room, status.State, labels)

	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	messages := make(chan live.DanmakuMsg, 1)
	done := make(chan error, 1)
	go func() {
		done <- c.ConnectDanmaku(ctx, room, func(msg live.DanmakuMsg) {
			select {
			case messages <- msg:
			default:
			}
		})
	}()
	select {
	case msg := <-messages:
		cancel()
		<-done
		if msg.Platform != live.PlatformKick || msg.User == "" || msg.Text == "" {
			t.Fatalf("invalid chat message: %+v", msg)
		}
		t.Logf("chat received user=%s text=%q", msg.User, msg.Text)
	case err := <-done:
		t.Fatalf("chat ended before a message: %v", err)
	case <-ctx.Done():
		t.Fatalf("chat timed out: %v", ctx.Err())
	}
}
