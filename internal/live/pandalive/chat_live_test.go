package pandalive

import (
	"context"
	"os"
	"testing"
	"time"

	"douyin/internal/live"
)

// Opt-in smoke test for an unrestricted public room. No message contents,
// room identifiers, account data or server replies belong in test logs.
func TestLiveChatGuest(t *testing.T) {
	if testing.Short() || os.Getenv("PANDALIVE_CHAT_LIVE") != "1" {
		t.Skip("requires PANDALIVE_CHAT_LIVE=1")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	p := NewProvider(nil)
	rooms, _, err := p.Rooms(ctx, 1)
	if err != nil {
		t.Fatal("could not list public rooms")
	}
	for _, room := range rooms {
		if room.IsAdult || room.State != live.StateLive {
			continue
		}
		connected, messages := 0, 0
		ctx = live.WithDanmakuStatus(ctx, func(up bool, err error) {
			if up {
				connected++
			}
		})
		_ = p.ConnectDanmaku(ctx, room.RoomID, func(msg live.DanmakuMsg) {
			if msg.Platform == live.PlatformPandaLive && msg.Text != "" {
				messages++
			}
			if messages == 3 {
				cancel()
			}
		})
		t.Logf("subscriptions=%d messages=%d", connected, messages)
		if connected == 0 || messages == 0 {
			t.Fatal("did not receive public chat")
		}
		return
	}
	t.Skip("no public rooms")
}
