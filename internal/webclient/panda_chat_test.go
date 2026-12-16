package webclient_test

import (
	"net/http"
	"strings"
	"testing"

	"douyin/internal/core"
	"douyin/internal/webclient"
)

func TestPandaChatGateway(t *testing.T) {
	const send = "/api/v1/pandalive/chat/send"
	const stream = "/api/v1/danmaku/ws?source=live&roomId=pandalive:host&status=1"
	const binding = "X-MyDouyin-Chat-Session"
	received := make(chan string, 8)
	api := server(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+coreToken || r.Header.Get("Cookie") != "" || r.Header.Get("Origin") != "" {
			t.Error("unexpected upstream credentials")
		}
		received <- r.Header.Get(binding)
		w.WriteHeader(204)
	}))
	info := core.Info{APIBaseURL: api, MediaBaseURL: api, Token: coreToken}
	base := server(t, webclient.New(info, "demo"))
	open := server(t, webclient.New(info, ""))
	origin := "https://" + strings.TrimPrefix(base, "http://")
	request(t, "POST", base+send, "{}", nil, 401)
	h := login(t, base)
	h.Set("X-Forwarded-Proto", "https")
	h.Set("Origin", origin)
	h.Set("Content-Type", "application/json")
	h.Set(binding, "client-injected")
	for _, tc := range []struct {
		k, v string
		code int
	}{
		{"X-Forwarded-Proto", "http", 403}, {"Origin", "", 403}, {"Origin", base, 403},
		{"Origin", "https://other.invalid", 403}, {"Origin", origin + "/path", 403},
		{"Sec-Fetch-Site", "cross-site", 403}, {"Content-Type", "text/plain", 415}, {"Content-Encoding", "gzip", 415},
	} {
		req := h.Clone()
		req.Set(tc.k, tc.v)
		request(t, "POST", base+send, "{}", req, tc.code)
	}
	request(t, "GET", base+send, "", h, 405)
	request(t, "POST", base+send+"?text=a", "{}", h, 403)
	request(t, "POST", base+send, strings.Repeat("a", 4097), h, 413)
	unprotected := h.Clone()
	unprotected.Set("Origin", "https://"+strings.TrimPrefix(open, "http://"))
	request(t, "POST", open+send, "{}", unprotected, 403)
	request(t, "GET", base+stream, "", h, 204)
	key := <-received
	request(t, "POST", base+send, "{}", h, 204)
	if len(key) != 64 || key == h.Get("Cookie") || key != <-received {
		t.Fatal("websocket and send request not bound to the same session")
	}
	h.Set("Cookie", login(t, base).Get("Cookie"))
	request(t, "POST", base+send, "{}", h, 204)
	if <-received == key {
		t.Fatal("different gateway sessions shared a binding")
	}
	h.Del("Origin")
	request(t, "GET", base+stream, "", h, 204)
	if <-received != "" {
		t.Fatal("legacy read-only socket got a send binding")
	}
	request(t, "GET", base+"/api/v1/modes", "", h, 204)
	if <-received != "" {
		t.Fatal("generic proxy accepted a forged binding")
	}
}
