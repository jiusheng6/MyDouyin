package remotejp

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/live"
	"douyin/internal/live/pandalive"
)

func TestPandaGatewayReadOnlyProfile(t *testing.T) {
	c := mockGateway(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/modes/live/detail" || r.URL.Query().Get("id") != "pandalive:host" || r.URL.Query().Get("extra") != `{"pandaProfile":true}` {
			t.Error("wrong read-only profile request")
		}
		io.WriteString(w, `{"card":{"source":"live","id":"pandalive:host","extra":{"pandaProfile":{"id":"host","nick":"Kit","avatar":"https://external.invalid/a","live":true,"replay":true}}}}`)
	}, func() (string, error) { return "viewer", nil })
	p := pandalive.NewRemote(c)
	defer p.Close()
	q, err := p.Profile(t.Context(), "host")
	if err != nil || !q.Replay || q.Avatar != "" || q.Nick != "Kit" {
		t.Fatal("bad profile", err)
	}
}

func TestPandaGatewayConfirmation(t *testing.T) {
	var confirmations atomic.Int32
	closed := make(chan struct{})
	c := mockGateway(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "DELETE" && r.URL.Path == "/api/v1/play/sess-live" {
			close(closed)
			return
		}
		if r.URL.Path != "/api/v1/play" || r.Method != "POST" || r.URL.RawQuery != "" || r.Header.Get("Origin") != "https://"+r.Host || r.Header.Get("Cookie") != "mydouyin_web=viewer" {
			t.Error("wrong play request")
		}
		var b map[string]any
		if json.NewDecoder(r.Body).Decode(&b) != nil || b["id"] != "pandalive:host" || b["heart"] != nil || b["pandaPassword"] != "1234" {
			t.Error("invalid request body")
		}
		if b["pandaConfirm"] == nil {
			w.WriteHeader(402)
			io.WriteString(w, `{"error":{"code":"panda_admission","admission":{"room":"host","account":"Viewer","hearts":130,"balance":200,"kind":"fan","token":"ticket"}}}`)
			return
		}
		if b["pandaConfirm"] != "ticket" {
			t.Error("wrong ticket")
		}
		confirmations.Add(1)
		io.WriteString(w, `{"source":"live","id":"pandalive:host","sessionId":"sess-live","isLive":true,"streamType":"hls","streamUrl":"/media/stream.m3u8","danmaku":{"wsEndpoint":"/api/v1/danmaku/ws?playSession=sess-live"}}`)
	}, func() (string, error) { return "viewer", nil })
	p := pandalive.NewRemote(c)
	defer p.Close()
	req := live.StreamRequest{Platform: live.PlatformPandaLive, RoomID: "host"}
	ctx := pandalive.WithRoomPassword(t.Context(), "host", "1234")
	_, err := p.ResolveStream(ctx, req)
	var q *pandalive.Admission
	if !errors.As(err, &q) || !q.ValidFor("host") || q.Hearts != 130 || q.Balance == nil || *q.Balance != 200 || confirmations.Load() != 0 {
		t.Fatal("invalid quote", err)
	}
	grant := new(pandalive.ChatGrant)
	plan, err := p.ResolveStream(pandalive.WithChatGrant(pandalive.WithAdmission(ctx, "desktop", q.Token), grant), req)
	if err != nil || !grant.Matches("host") || plan.HlsURL == "" || confirmations.Load() != 1 {
		t.Fatal("failed admission", err)
	}
	plan.Release()
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("lease not released")
	}
}
