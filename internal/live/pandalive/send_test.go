package pandalive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"douyin/internal/live"
)

func TestPandaPlainChat(t *testing.T) {
	for _, text := range []string{"안녕하세요", "中文 🙂", "!!!", "！！！", strings.Repeat("🎉", MaxChatRunes)} {
		if err := ValidateChatText(text); err != nil {
			t.Fatal(err)
		}
	}
	for _, text := range []string{"", "   ", " /command", "／command", "x\r\ny", "\xff", "a\u2028b", "\x00", strings.Repeat("字", MaxChatRunes+1)} {
		if ValidateChatText(text) == nil {
			t.Error("non-plain or oversized comment accepted")
		}
	}
}

func TestPandaChatAccountGate(t *testing.T) {
	for _, tc := range []struct {
		body    string
		allowed bool
	}{
		{guest, false}, {signedIn, false}, {verifiedLogin, true},
		{strings.Replace(signedIn, `"isLogin":true`, `"isLogin":true,"authYN":"Y"`, 1), true},
		{strings.Replace(signedIn, `"userInfo":`, `"siteMode":{"mode":"g"},"userInfo":`, 1), true},
		{strings.Replace(guest, `"userInfo":`, `"siteMode":{"mode":"g"},"userInfo":`, 1), false},
	} {
		var r response
		if err := json.Unmarshal([]byte(tc.body), &r); err != nil || r.canChat() != tc.allowed {
			t.Errorf("account access got %v, want %v", r.canChat(), tc.allowed)
		}
	}
}

var writePlay = strings.Replace(chatPlay, `"media":{`, `"chatServer":{"t":123,"token":"chat-secret"},"media":{"code":"ABCD",`, 1)

func TestPandaSendAfterSubscribeAndRefresh(t *testing.T) {
	p := chatFixture(t, true, func(ctx context.Context, conn *websocket.Conn) {
		if !chatHandshake(t, ctx, conn, 1) {
			return
		}
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"id":2,"result":{}}`))
		var refresh chatCommand
		if wsjson.Read(ctx, conn, &refresh) != nil || refresh.Method != chatRefresh {
			t.Error("missing refresh")
			return
		}
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"id":3,"result":{"expires":true,"ttl":60}}
{"result":{"channel":"42","data":{"data":{"type":"chatter","message":"after refresh"}}}}`))
		_, _, _ = conn.Read(ctx)
	})
	config, posts := 0, 0
	base := p.guest.client.Transport
	mock := chatTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.String() {
		case apiBase + "live/play":
			return reply(writePlay), nil
		case apiBase + "config/block":
			config++
			if r.Header.Get("Cookie") != "" || r.FormValue("type") != "ad" || len(r.Form) != 1 {
				t.Error("filter request leaked private data")
			}
			return reply(`{"result":true,"adWords":["BLOCK"]}`), nil
		case apiBase + "chat/message":
			posts++
			if r.Method != "POST" || r.Header.Get("Cookie") != "sessKey=sample" || r.Header.Get("Referer") != origin+"/play/host" || r.Header.Get("Origin") != origin || r.ParseForm() != nil {
				t.Error("unexpected send request")
			}
			token := "test-watch"
			if posts == 2 {
				token = "test-renewed"
			}
			want := url.Values{"token": {token}, "message": {"안녕 & 🙂"}, "roomid": {"ABCD"}, "channel": {"42"}, "t": {"123"}, "chatToken": {"chat-secret"}}
			if !reflect.DeepEqual(r.PostForm, want) {
				t.Error("wrong fields or stale token")
			}
			return reply(`{"result":true}`), nil
		}
		return base.RoundTrip(r)
	})
	p.guest.client.Transport = mock
	p.session().client.Transport = mock
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	send := func() {
		t.Helper()
		if !p.CanSendChat() || !p.CanSendChatTo("host") || p.CanSendChatTo("other") {
			t.Fatal("wrong room access")
		}
		if _, err := p.SendChat(ctx, "other", "hello"); err != errChatNotConnected {
			t.Fatal("wrong room accepted")
		}
		if _, err := p.SendChat(ctx, "host", "Ｂ-l o c k"); err != errChatFiltered {
			t.Fatal("filter not applied")
		}
		msg, err := p.SendChat(ctx, "host", "  안녕 & 🙂  ")
		if err != nil || msg != (live.DanmakuMsg{}) {
			t.Fatalf("send failed or synthesized echo: %v", err)
		}
	}
	if p.CanSendChat() || p.CanSendChatTo("host") {
		t.Fatal("authorized before subscription")
	}
	ctx = live.WithDanmakuStatus(ctx, func(up bool, err error) {
		if up {
			send()
		}
	})
	err := p.ConnectDanmaku(ctx, "host", func(live.DanmakuMsg) { send(); cancel() })
	if !errors.Is(err, context.Canceled) || config != 1 || posts != 2 || p.CanSendChat() || p.CanSendChatTo("host") {
		t.Fatalf("posts=%d config=%d err=%v", posts, config, err)
	}
}

func senderFixture(t *testing.T, body string, send func(*http.Request) (*http.Response, error)) (*Provider, *chatWriter) {
	t.Helper()
	p := NewProvider(&http.Client{Transport: chatTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.String() {
		case apiBase + loginEndpoint:
			return reply(verifiedLogin), nil
		case apiBase + "config/block":
			return reply(`{"result":true,"adWords":[]}`), nil
		case apiBase + "chat/message":
			if send != nil {
				return send(r)
			}
		}
		t.Fatal("unexpected request")
		return nil, nil
	})})
	if _, err := p.SignIn(t.Context(), testCookies()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.SignOut)
	var room response
	if err := json.Unmarshal([]byte(body), &room); err != nil {
		t.Fatal(err)
	}
	w := p.registerWriter(t.Context(), p.session(), live.StreamPlan{RoomID: "host", Referer: origin + "/play/host"}, &room)
	return p, w
}

func TestPandaSendRoomScopeAndSignOut(t *testing.T) {
	for _, body := range []string{chatPlay, strings.Replace(writePlay, `"code":"ABCD"`, `"code":null`, 1), strings.Replace(writePlay, `"userIdx":42`, `"userIdx":43`, 1)} {
		p, w := senderFixture(t, body, nil)
		if w != nil || p.CanSendChatTo("host") {
			t.Fatal("missing or mismatched watch grants")
		}
	}
	p, first := senderFixture(t, writePlay, nil)
	if first == nil {
		t.Fatal("no writer")
	}
	var room response
	if err := json.Unmarshal([]byte(writePlay), &room); err != nil {
		t.Fatal(err)
	}
	add := func() *chatWriter {
		return p.registerWriter(t.Context(), p.session(), live.StreamPlan{RoomID: "host"}, &room)
	}
	second := add()
	p.removeWriter(first)
	if second == nil || !p.CanSendChatTo("host") {
		t.Fatal("closing older socket revoked newer one")
	}
	p.removeWriter(add())
	if !p.CanSendChatTo("host") {
		t.Fatal("closing newer socket revoked older one")
	}
	p.SignOut()
	if _, err := p.SendChat(t.Context(), "host", "ok"); err != live.ErrChatSignedOut || p.CanSendChat() {
		t.Fatal("sign-out did not revoke writes")
	}
}

func TestPandaSignOutDuringChatRules(t *testing.T) {
	p, _ := senderFixture(t, writePlay, nil)
	p.guest.client.Transport = transport(func(r *http.Request) *http.Response {
		if r.URL.Path != "/v1/config/block" {
			t.Fatal("unexpected request")
		}
		p.SignOut()
		return reply(`{"result":true,"adWords":[]}`)
	})
	if _, err := p.SendChat(t.Context(), "host", "hello"); err == nil || p.CanSendChat() {
		t.Fatal("stale member could send after sign-out")
	}
}

func TestPandaRoomModeration(t *testing.T) {
	freeze := `"roomFreezeInfo":{"enable":true,"fanExcpt":"N","managerExcpt":"Y"},`
	for _, staff := range []bool{false, true} {
		body := strings.Replace(writePlay, `"media":`, freeze+fmt.Sprintf(`"fan":{"isManager":%t},"media":`, staff), 1)
		p, w := senderFixture(t, body, nil)
		if w == nil || p.CanSendChatTo("host") != staff {
			t.Fatal("initial freeze role mismatch")
		}
		p.updateChatAccess(w, []byte(`{"data":{"type":"FreezeOff"}}`))
		if !p.CanSendChatTo("host") {
			t.Fatal("unfreeze did not restore sending")
		}
		p.updateChatAccess(w, []byte(`{"data":{"type":"FreezeOn","message":{"freezeFanExcpt":"N","freezeManagerExcpt":"N"}}}`))
		if p.CanSendChatTo("host") {
			t.Fatal("updated freeze ignored")
		}
	}
}

func TestPandaSendFailuresNoRetry(t *testing.T) {
	until := time.Now().Add(time.Minute).UnixMilli()
	for _, tc := range []struct {
		code string
		want error
	}{
		{"FreezeOn", errChatMuted}, {"MuteOn", errChatMuted}, {"PaperingOn", errChatTooFast}, {"other", errChatRejected}, {"network", live.ErrChatNoReceipt},
	} {
		t.Run(tc.code, func(t *testing.T) {
			posts := 0
			p, _ := senderFixture(t, writePlay, func(*http.Request) (*http.Response, error) {
				posts++
				if tc.code == "network" {
					return nil, errors.New("private transport details")
				}
				r := reply(fmt.Sprintf(`{"result":false,"message":"private reply","errorData":{"code":%q,"muteTime":%d,"paperingBlockTime":"%d"}}`, tc.code, until, until))
				r.StatusCode = http.StatusBadRequest
				return r, nil
			})
			if _, err := p.SendChat(t.Context(), "host", "test"); err != tc.want || posts != 1 {
				t.Fatal("unsanitized response or automatic retry")
			}
			if tc.want == errChatMuted || tc.want == errChatTooFast {
				if _, err := p.SendChat(t.Context(), "host", "test"); err != tc.want || posts != 1 || p.CanSendChatTo("host") {
					t.Fatal("restriction not enforced")
				}
			}
		})
	}
}
