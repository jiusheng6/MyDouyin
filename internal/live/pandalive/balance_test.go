package pandalive

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"douyin/internal/live"
)

func TestPandaBalanceUsesCurrentAccount(t *testing.T) {
	body := signedIn
	calls := 0
	p := NewProvider(&http.Client{Transport: transport(func(r *http.Request) *http.Response {
		if r.URL.Path != "/v1/member/login_info" {
			t.Fatalf("unexpected call %s", r.URL.Path)
		}
		calls++
		return reply(body)
	})})
	ctx := t.Context()
	if _, err := p.Balance(ctx); !IsLoginExpired(err) || calls != 0 {
		t.Fatal("guest queried balance")
	}
	if _, err := p.SignIn(ctx, testCookies()); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Balance(ctx); !errors.Is(err, ErrBalanceUnavailable) {
		t.Fatal("missing balance must not be zero")
	}
	for _, tc := range []struct {
		raw  string
		want int64
	}{{"0", 0}, {`"357"`, 357}, {"42", 42}, {"null", -1}, {"-1", -1}, {"1.5", -1}, {`"invalid"`, -1}} {
		body = strings.Replace(signedIn, `"isLogin"`, `"coinHave":`+tc.raw+`,"isLogin"`, 1)
		n, err := p.Balance(ctx)
		if tc.want < 0 {
			if !errors.Is(err, ErrBalanceUnavailable) {
				t.Errorf("%s accepted", tc.raw)
			}
		} else if err != nil || n != tc.want {
			t.Errorf("%s: %d %v", tc.raw, n, err)
		}
	}
	body = strings.Replace(signedIn, `"id":"test"`, `"id":"other","coinHave":321`, 1)
	if _, err := p.Balance(ctx); !IsLoginExpired(err) {
		t.Fatal("different account balance was accepted")
	}
}

func TestPandaRoomAccessBeforeWatch(t *testing.T) {
	for _, tc := range []struct {
		kind live.PandaRoomType
		want error
	}{{live.PandaCharge, ErrAdmissionDenied}, {live.PandaFan, ErrAdmissionDenied}} {
		media := strings.Replace(liveMedia, `"type":"free"`, `"type":"`+string(tc.kind)+`","isPw":true`, 1)
		p := NewProvider(&http.Client{Transport: transport(func(r *http.Request) *http.Response {
			switch r.URL.Path {
			case "/v1/member/login_info":
				return reply(signedIn)
			case "/v1/live/bj_list":
				return reply(strings.Replace(profiles, liveMedia, media, 1))
			case "/v1/live/index":
				return reply(`{"result":true,"list":[` + media + `]}`)
			case "/v1/live/play":
				if r.FormValue("action") != "watch" || r.FormValue("heart") != "" || r.FormValue("password") != "0042" {
					t.Fatal("only a permission check is allowed")
				}
				return reply(`{"result":false,"errorData":{"code":"needFan","info":{"needCoin":100}}}`)
			default:
				t.Fatalf("must not issue %s", r.URL.Path)
				return nil
			}
		})})
		ctx := WithRoomPassword(t.Context(), "host", "0042")
		if _, err := p.SignIn(ctx, testCookies()); err != nil {
			t.Fatal(err)
		}
		rows, _, err := p.Catalog(ctx, "", 1)
		if err != nil || len(rows) != 1 || rows[0].PandaRoomType != tc.kind || !rows[0].PasswordRequired {
			t.Fatalf("%v: %+v %v", tc.kind, rows, err)
		}
		if _, _, err := p.watch(ctx, p.session(), "host"); !errors.Is(err, tc.want) {
			t.Fatalf("%v: %v", tc.kind, err)
		}
		if err := p.session().accessWithPassword(broadcast{Type: string(tc.kind), IsPw: true}); err == nil {
			t.Fatal("password overrode restricted access")
		}
	}
}

type balanceTransport struct {
	RemoteTransport
	body string
}

func (b *balanceTransport) JSON(_ context.Context, method, path string, body, out any) error {
	if method != "GET" || path != "/api/v1/auth/live/pandalive?balance=1" || body != nil {
		return errors.New("unexpected balance request")
	}
	return json.Unmarshal([]byte(b.body), out)
}

func TestPandaRemoteBalanceAndGates(t *testing.T) {
	tr := &balanceTransport{body: `{"signedIn":true,"account":"Viewer","balance":0}`}
	p := NewRemote(tr)
	defer p.Close()
	if n, err := p.Balance(t.Context(), "Viewer"); err != nil || n != 0 {
		t.Fatalf("balance: %d %v", n, err)
	}
	for _, body := range []string{
		`{"signedIn":false,"account":"Viewer","balance":321}`,
		`{"signedIn":true,"account":"Viewer"}`,
		`{"signedIn":true,"account":"Viewer","balance":-1}`,
		`{"signedIn":true,"account":"Other","balance":25}`,
	} {
		tr.body = body
		if _, err := p.Balance(t.Context(), "Viewer"); err == nil {
			t.Fatal("invalid remote balance accepted")
		}
	}
	var c remoteCard
	c.Source, c.ID, c.Extra.Platform, c.Extra.RoomID = "live", "pandalive:host", live.PlatformPandaLive, "host"
	c.Extra.PandaRoomType, c.Extra.PasswordRequired = live.PandaFan, true
	if r, ok := p.room(c); !ok || r.PandaRoomType != live.PandaFan || !r.PasswordRequired {
		t.Fatal("lost remote gate")
	}
	c.Extra.PandaRoomType = "other"
	if _, ok := p.room(c); ok {
		t.Fatal("unknown type treated as free")
	}
}
