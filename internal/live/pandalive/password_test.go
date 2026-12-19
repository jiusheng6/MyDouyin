package pandalive

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"douyin/internal/live"
)

func TestDirectoryAndLiveMatches(t *testing.T) {
	p := NewProvider(&http.Client{Transport: transport(func(r *http.Request) *http.Response {
		if r.FormValue("searchVal") != "Exact9" || r.FormValue("offset") != "0" {
			t.Error("wrong query")
		}
		if r.URL.Path == "/v1/live/index" {
			return reply(`{"result":true,"list":[` + liveMedia + `]}`)
		}
		if r.URL.Path != "/v1/live/bj_list" {
			t.Error("unexpected endpoint")
		}
		return reply(`{"result":true,"list":[
         {"userId":"Host","media":` + liveMedia + `},
         {"userId":"blocked","blockService":true},
         {"userId":"exact9","userNick":"별","media":null},
         {"userId":"wrong","media":` + liveMedia + `},
         {"userId":"paid","media":{"isLive":true,"type":"paid"}}]}`)
	})})
	got, err := p.SearchRooms(t.Context(), " Exact9 ", 10)
	if err != nil || len(got) != 2 || got[0].RoomID != "exact9" || got[0].State != live.StateOffline || got[1].RoomID != "host" {
		t.Fatalf("results %+v %v", got, err)
	}
}

func TestPasswordWatchBoundToRoom(t *testing.T) {
	locked := func(s string) string { return strings.Replace(s, `"type":"free"`, `"type":"free","isPw":true`, 1) }
	require := true
	watches := 0
	p := NewProvider(&http.Client{Transport: transport(func(r *http.Request) *http.Response {
		if r.URL.RawQuery != "" || strings.Contains(r.Referer(), "0042") {
			t.Error("password leaked in URL")
		}
		switch r.URL.Path {
		case "/v1/member/login_info":
			return reply(signedIn)
		case "/v1/live/bj_list":
			if require {
				return reply(locked(profiles))
			}
			return reply(profiles)
		case "/v1/live/play":
			watches++
			if require {
				if r.PostFormValue("password") != "0042" {
					t.Error("password was modified")
				}
				return reply(locked(playing))
			}
			if r.PostFormValue("password") != "" {
				t.Error("ordinary room received a password")
			}
			return reply(playing)
		}
		t.Fatal("unexpected endpoint")
		return nil
	})})
	ctx := t.Context()
	if _, err := p.SignIn(ctx, testCookies()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.watch(WithRoomPassword(ctx, "other", "0042"), p.session(), "host"); !errors.Is(err, ErrPasswordRequired) || watches != 0 {
		t.Fatal("password sent across rooms")
	}
	ctx = WithRoomPassword(ctx, "Host", "0042")
	if plan, _, err := p.watch(ctx, p.session(), "host"); err != nil || plan.HlsURL != stream {
		t.Fatal("password auth failed")
	}
	require = false
	if _, _, err := p.watch(ctx, p.session(), "host"); err != nil || watches != 2 {
		t.Fatal("room unlocked")
	}
}

type privateRoomRelay struct {
	t        *testing.T
	released chan struct{}
	socket   bool
}

func (f *privateRoomRelay) LocalURL(_ string) (string, error) {
	return "http://127.0.0.1:51000/media/player", nil
}
func (f *privateRoomRelay) JSON(_ context.Context, method, path string, body, out any) error {
	if strings.Contains(path, "0079") {
		f.t.Error("secret in path")
	}
	switch {
	case strings.HasPrefix(path, "/api/v1/modes/live/feed?"):
		return json.Unmarshal([]byte(`{"items":[]}`), out)
	case strings.HasPrefix(path, "/api/v1/modes/live/detail?"):
		return json.Unmarshal([]byte(`{"card":{"source":"live","id":"pandalive:host","author":"별","extra":{"platform":"pandalive","roomId":"host","state":"offline"}}}`), out)
	case method == "DELETE":
		close(f.released)
		return nil
	case method == "POST" && path == "/api/v1/play":
		if body.(map[string]any)["pandaPassword"] != "0079" {
			f.t.Error("password missing")
		}
		return json.Unmarshal([]byte(`{"source":"live","id":"pandalive:host","sessionId":"sess-sample","isLive":true,"streamType":"hls","streamUrl":"/media/test"}`), out)
	}
	return errors.New("unexpected route")
}
func (f *privateRoomRelay) WebSocket(_ context.Context, path string, _ func([]byte)) error {
	u, err := url.Parse(path)
	if err != nil || u.Query().Get("playSession") != "sess-sample" || strings.Contains(path, "0079") {
		f.t.Error("socket must receive only the player reference")
	}
	f.socket = true
	return context.Canceled
}
func TestPasswordRelayAndLegacyExactID(t *testing.T) {
	f := &privateRoomRelay{t: t, released: make(chan struct{})}
	p := NewRemote(f)
	defer p.Close()
	got, _, err := p.Catalog(t.Context(), "host", 1)
	if err != nil || len(got) != 1 || got[0].State != live.StateOffline || got[0].Anchor != "별" {
		t.Fatalf("old server exact lookup: %v %v", got, err)
	}
	grant := new(ChatGrant)
	ctx := WithRoomPassword(WithChatGrant(t.Context(), grant), "host", "0079")
	plan, err := p.ResolveStream(ctx, live.StreamRequest{RoomID: "host"})
	if err != nil {
		t.Fatal(err)
	}
	_ = p.ConnectDanmaku(WithChatGrant(t.Context(), grant), "host", nil)
	if !f.socket {
		t.Fatal("missing chat attempt")
	}
	plan.Release()
	select {
	case <-f.released:
	case <-time.After(2 * time.Second):
		t.Fatal("player not released")
	}
}
