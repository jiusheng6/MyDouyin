package core

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"douyin/internal/live"
	"douyin/internal/netproxy"
)

// newNamedServer answers every request, plain or as a forward proxy, with
// its name: Twitch's GraphQL as a channel whose display name it is, anything
// else as the body.
func newNamedServer(t *testing.T, name string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/gql" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"data":{"user":{"login":"shroud","displayName":"`+name+`"}}}`)
			return
		}
		_, _ = io.WriteString(w, name)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// #940: ModeLive reaches Twitch's API, media and images through the overseas
// proxy of the settings and follows a change of it; the domestic platforms
// do not go through it.
func TestLiveTwitchUsesOverseasProxyDomesticDoesNot(t *testing.T) {
	origin := newNamedServer(t, "origin")
	proxy1 := newNamedServer(t, "proxy-1")
	proxy2 := newNamedServer(t, "proxy-2")
	// Keep the domestic branch deterministic even with a system proxy or slow DNS.
	t.Cleanup(func() { _ = netproxy.SetRuntimeSystemProxy("") })

	c := startCore(t, Config{SystemProxy: origin.URL})
	setProxy := func(u string) {
		t.Helper()
		if _, err := c.applySettings([]byte(`{"proxyUrl":"` + u + `"}`)); err != nil {
			t.Fatal(err)
		}
	}
	setProxy(proxy1.URL)
	a, err := c.mode(ModeLive)
	if err != nil {
		t.Fatal(err)
	}
	lm := a.(*liveMode)
	tw := lm.hub.Twitch()
	tw.GQLURL = origin.URL + "/gql"

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	check := func(proxy string) {
		t.Helper()
		st, err := tw.CheckStatus(ctx, "shroud")
		if err != nil {
			t.Fatalf("Twitch CheckStatus: %v", err)
		}
		if st.Anchor != proxy {
			t.Errorf("Twitch GraphQL answered by %q, want %q", st.Anchor, proxy)
		}
		media := newLiveStreamClient(lm, live.PlatformTwitch)
		if media == nil {
			t.Fatal("Twitch streams through the media default, which knows no overseas proxy")
		}
		resp, err := media.Get(origin.URL + "/seg.ts")
		if err != nil {
			t.Fatalf("Twitch media: %v", err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(body) != proxy {
			t.Errorf("Twitch media answered by %q, want %q", body, proxy)
		}
		img, _, ok, err := lm.Image(ctx, "http://static-cdn.jtvnw.net/jtv_user_pictures/shroud.png")
		if !ok || err != nil || string(img) != proxy {
			t.Errorf("Twitch image = %q, %v, %v; want answered by %q", img, ok, err, proxy)
		}
		img, _, ok, err = lm.Image(ctx, "http://cdn.pandalive.co.kr/avatar.png")
		if !ok || err != nil || string(img) != proxy {
			t.Errorf("PandaLive image = %q, %v, %v; want answered by %q", img, ok, err, proxy)
		}
		img, _, ok, err = lm.Image(ctx, "http://huyaimg.msstatic.com/cover.jpg")
		if !ok || err != nil || string(img) != "origin" {
			t.Errorf("Huya image = %q, %v, %v; want system route", img, ok, err)
		}
	}
	check("proxy-1")
	setProxy(proxy2.URL)
	check("proxy-2")
}

// The 19+ tab leads SOOP's areas and its cards say 19+ (#2005).
func TestLiveAdultArea(t *testing.T) {
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/broadcast-main-list" && r.FormValue("actionType") == "3":
			_, _ = io.WriteString(w, `{"data":{"broadcasts":[{"userId":"grownup","broadTitle":"방송","categoryName":"토크","broadGrade":19,"currentViewCnt":42}]}}`)
		case r.URL.Path == "/broadcast-main-list":
			_, _ = io.WriteString(w, `{"data":{"broadcasts":[{"userId":"anyone","broadCateNo":"1","categoryName":"토크"}]}}`)
		default:
			_, _ = io.WriteString(w, `{"result":true,"list":[{"userId":"anyone","isLive":true}],"page":{"page":1,"lastPage":1}}`)
		}
	}))
	defer origin.Close()
	c := startCore(t, Config{})
	a, err := c.mode(ModeLive)
	if err != nil {
		t.Fatal(err)
	}
	lm := a.(*liveMode)
	lm.hub.SOOP().APIURL = origin.URL
	feed := func(p live.Platform) FeedPage {
		t.Helper()
		page, err := lm.directory(t.Context(), p, FeedQuery{Filter: url.Values{"area0": {live.AdultArea.ID}}})
		if err != nil || len(page.Filters) == 0 || len(page.Filters[0].Options) < 2 || page.Filters[0].Options[1].Label != "19+" {
			t.Fatalf("%s: %+v, %v", p, page.Filters, err)
		}
		return page
	}
	if page := feed(live.PlatformSOOP); len(page.Items) != 1 || page.Items[0].Subtitle != "19+ · 토크 · 42人气" {
		t.Errorf("SOOP: %+v", page.Items)
	}
}
