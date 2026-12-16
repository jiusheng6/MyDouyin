package pandalive

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"testing"
	"time"

	"douyin/internal/live"
)

const mockChatID = "1234567890abcdef1234567890abcdef"
const chatReady = `{"type":"pandaStatus","online":true,"canSend":true,"chatId":"` + mockChatID + `"}`

type chatRelayFixture struct {
	RemoteTransport
	socket func(context.Context, func([]byte))
	post   func(context.Context, map[string]string, any) error
}

func (f *chatRelayFixture) WebSocket(ctx context.Context, path string, on func([]byte)) error {
	u, e := url.Parse(path)
	if e != nil || u.Path != "/api/v1/danmaku/ws" || u.Query().Get("status") != "1" || u.Query().Get("roomId") != "pandalive:host123" {
		return errors.New("unexpected handshake")
	}
	on(nil)
	f.socket(ctx, on)
	return ctx.Err()
}
func (f *chatRelayFixture) JSON(ctx context.Context, method, path string, body, out any) error {
	if method != http.MethodPost || path != "/api/v1/pandalive/chat/send" {
		return errors.New("unexpected path")
	}
	return f.post(ctx, body.(map[string]string), out)
}
func TestPandaRelaySend(t *testing.T) {
	f := &chatRelayFixture{}
	p := NewRemote(f)
	defer p.Close()
	n, events := 0, 0
	var loggedIn, waiting bool
	ctx := live.WithDanmakuStatus(t.Context(), func(up bool, err error) { loggedIn = up; waiting = errors.Is(err, ErrAwaitingChat) })
	f.post = func(_ context.Context, req map[string]string, out any) error {
		n++
		if len(req) != 3 || req["roomId"] != "host123" || req["chatId"] != mockChatID || req["text"] != "안녕!" {
			t.Fatal("wrong request")
		}
		return json.Unmarshal([]byte(`{"ok":true}`), out)
	}
	f.socket = func(_ context.Context, on func([]byte)) {
		on([]byte(`{"text":" "}`))
		if loggedIn || !waiting || p.CanSendChat() {
			t.Fatal("gateway handshake must not grant chat")
		}
		on([]byte(`{"text":"legacy"}`))
		if !loggedIn || p.CanSendChat() {
			t.Fatal("legacy servers are read-only")
		}
		on([]byte(`{"type":"pandaStatus","online":true,"canSend":true,"chatId":"bad"}`))
		if p.CanSendChat() {
			t.Fatal("invalid handle")
		}
		on([]byte(chatReady))
		if !p.CanSendChatTo("host123") || p.CanSendChatTo("other") {
			t.Fatal("wrong room permission")
		}
		if _, e := p.SendChat(ctx, "other", "안녕!"); e == nil {
			t.Fatal("sent to a different room")
		}
		if _, e := p.SendChat(ctx, "host123", "  "); e == nil {
			t.Fatal("empty message")
		}
		m, e := p.SendChat(ctx, "host123", " 안녕! ")
		if e != nil || m.Text != "" || n != 1 {
			t.Fatalf("send %v posts=%d", e, n)
		}
		on([]byte(`{"id":"123","text":"안녕!"}`))
		on([]byte(`{"type":"pandaStatus","online":false}`))
		if loggedIn || p.CanSendChat() {
			t.Fatal("lost upstream did not revoke send")
		}
		on([]byte(`{"text":"stale"}`))
		on([]byte(chatReady))
	}
	err := p.ConnectDanmaku(ctx, "host123", func(m live.DanmakuMsg) {
		events++
		if events == 2 && m.ID != "123" {
			t.Fatal("missing id")
		}
	})
	if err != nil || p.CanSendChat() || events != 2 || n != 1 {
		t.Fatalf("close %v events=%d posts=%d", err, events, n)
	}
}

func TestPandaRelayClosingCancelsPendingSend(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	started, done := make(chan struct{}), make(chan error, 1)
	f := &chatRelayFixture{}
	p := NewRemote(f)
	defer p.Close()
	f.post = func(ctx context.Context, _ map[string]string, _ any) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	}
	f.socket = func(ctx context.Context, on func([]byte)) {
		on([]byte(chatReady))
		go func() { _, e := p.SendChat(ctx, "host123", "hi"); done <- e }()
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("post did not start")
		}
		on([]byte(`{"type":"pandaStatus","online":false}`))
		select {
		case e := <-done:
			if !errors.Is(e, context.Canceled) {
				t.Fatalf("send: %v", e)
			}
		case <-ctx.Done():
			t.Fatal("revocation did not cancel send")
		}
	}
	if err := p.ConnectDanmaku(ctx, "host123", nil); err != nil {
		t.Fatal(err)
	}
}
