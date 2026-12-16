package livehub

import (
	"context"
	"douyin/internal/live"
	"douyin/internal/live/pandalive"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
)

type pandaSendRelay struct {
	pandalive.RemoteTransport
	posted int
	check  func()
}

func (f *pandaSendRelay) WebSocket(_ context.Context, _ string, on func([]byte)) error {
	on(nil)
	on([]byte(`{"type":"pandaStatus","online":true,"canSend":true,"chatId":"1234567890abcdef1234567890abcdef"}`))
	f.check()
	return nil
}
func (f *pandaSendRelay) JSON(_ context.Context, method, path string, body, out any) error {
	f.posted++
	b := body.(map[string]string)
	if method != http.MethodPost || path != "/api/v1/pandalive/chat/send" || b["roomId"] != "host123" || b["text"] != "你好" || b["chatId"] != "1234567890abcdef1234567890abcdef" {
		return errors.New("unexpected relay post")
	}
	return json.Unmarshal([]byte(`{"ok":true}`), out)
}
func TestPandaHubSendScope(t *testing.T) {
	const p = live.PlatformPandaLive
	local := &fakeLocalPanda{}
	h, err := New(Config{HTTPClient: &http.Client{Transport: local}})
	if err != nil {
		t.Fatal(err)
	}
	f := &pandaSendRelay{}
	defer h.SetRemotePanda(nil)
	h.SetRemotePanda(f)
	f.check = func() {
		if !h.CanSendDanmaku(p) || !h.CanSendDanmakuTo(p, "host123") || h.CanSendDanmakuTo(p, "another") {
			t.Fatal("send enabled for wrong rooms")
		}
		if _, e := h.SendDanmaku(t.Context(), p, "another", "你好"); e == nil {
			t.Fatal("cross-room post allowed")
		}
		if got, e := h.SendDanmaku(t.Context(), p, "host123", "你好"); e != nil || got.Text != "" {
			t.Fatalf("send: %v", e)
		}
		h.SetRemotePanda(&pandaSendRelay{})
		if h.CanSendDanmaku(p) || h.CanSendDanmakuTo(p, "host123") {
			t.Fatal("switched route retained permission")
		}
		if _, e := h.SendDanmaku(t.Context(), p, "host123", "你好"); e == nil {
			t.Fatal("post transferred to replacement route")
		}
	}
	_ = h.ConnectDanmaku(t.Context(), p, "host123", nil)
	if f.posted != 1 || local.calls.Load() != 0 {
		t.Fatal("duplicate or unintended local post")
	}
}
