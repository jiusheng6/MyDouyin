package plugin

import (
	"bytes"
	"context"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

// Exercise the same installable bundle and pure Go JS engine used in both
// clients. No external requests, site content or browser credentials needed.
func hanimeBundleInstance(t *testing.T) Instance {
	t.Helper()
	reg, err := NewRegistry(RegistryOptions{PluginsDir: t.TempDir(), DisableBuiltin: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reg.Close() })
	b, ok := BuiltinBundle("hanime")
	if !ok {
		t.Fatal("missing hanime bundle")
	}
	m, err := reg.Install(b)
	if err != nil {
		t.Fatal(err)
	}
	if m.EffectiveGroup() != GroupVODDrama || LoginOrigin(m) != "hanime1.me" || !m.HasCapability(CapSearch) || m.HasCapability(CapCookieAuth) {
		t.Fatalf("bad manifest: %s", m.ID)
	}
	if _, err := png.Decode(bytes.NewReader(m.PNGBytes)); err != nil {
		t.Fatal(err)
	}
	if id, _, _, ok := m.MatchOpen("https://hanime1.me/watch?v=321"); !ok || id != "321" {
		t.Fatal("invalid open target")
	}
	if _, _, _, ok := m.MatchOpen("321"); ok {
		t.Fatal("intercepts unrelated numeric searches")
	}
	inst, err := reg.Open("hanime")
	if err != nil {
		t.Fatal(err)
	}
	return inst
}

func hanimeInstance(t *testing.T, page func(*http.Request) (int, string)) Instance {
	t.Helper()
	inst := hanimeBundleInstance(t)
	inst.(*scriptInstance).net.tr.RegisterProtocol("https", webTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodGet || r.URL.Host != "hanime1.me" || r.URL.Scheme != "https" {
			t.Errorf("unexpected request %v", r.URL)
		}
		status, html := page(r)
		return &http.Response{Request: r, Header: http.Header{"Content-Type": {"text/html"}}, StatusCode: status, Body: io.NopCloser(strings.NewReader(html))}, nil
	}))
	return inst
}

func TestHanimeBrowseAndResolve(t *testing.T) {
	ctx := context.Background()
	var watches atomic.Int32
	inst := hanimeInstance(t, func(r *http.Request) (int, string) {
		switch r.URL.Path {
		case "/":
			return 200, `<div id="home-rows-wrapper"><a href="/watch?v=321&amp;x=y"><img src="https://vdownload.hembed.com/a.jpg">
    <div class="home-rows-videos-title">示例 &#x4e00; &amp; B</div><div class="duration">12:13</div></a>
    <a href="/watch?v=321">Repeats</a><a href="https://test.invalid/watch?v=456">Not local</a>
    <script>const a='<a href="/watch?v=10">invalid</a>';</script></div>`
		case "/search":
			if r.URL.Query().Get("query") != "A & 中文" || r.URL.Query().Get("page") != "2" || len(r.URL.Query()) != 2 {
				t.Errorf("bad search parameters %q", r.URL.RawQuery)
			}
			return 200, `<div class="horizontal-card item"><a href="https://hanime1.me/watch?v=321"><img data-src="/lazy.jpg" src="/preview.jpg"></a>
    <div class="title">Test &#65;</div></div><div class="horizontal-card"><a href="/watch?v=322"></a><h4 class="video-title"><a href="/watch?v=322">Test B</a></h4></div>
    <ul class="pagination"><li><a href="/search?query=abc&amp;page=3">Next</a></li></ul>`
		case "/watch":
			watches.Add(1)
			if r.URL.RawQuery != "v=321" {
				t.Errorf("bad watch query %s", r.URL.RawQuery)
			}
			return 200, `<h1 id="shareBtn-title">示例</h1><div class="video-caption-text">简介</div>
     <video id="ad"><source src="https://vdownload.hembed.com/other.mp4"></video>
     <video poster="//hanime1.me/p.jpg" id="player"><source src="https://vdownload.hembed.com/m.mp4?a=1&amp;b=2" type="video/mp4" size="720">
       <source size="1080" type="application/x-mpegURL" src="https://vdownload.hembed.com/m.m3u8">
       <source src="https://bad.invalid/file.mp4" size="2160"></video>`
		}
		t.Errorf("unexpected path %s", r.URL.Path)
		return 404, ""
	})
	home, err := inst.HomeFeed(ctx, "")
	if err != nil || len(home.Sections) != 1 || len(home.Sections[0].Cards) != 1 {
		t.Fatalf("home: %+v %v", home, err)
	}
	if card := home.Sections[0].Cards[0]; card.ID != "321" || card.Title != "示例 一 & B" || card.Remarks != "12:13" || !card.Playable || card.PosterURL != "https://vdownload.hembed.com/a.jpg" {
		t.Fatalf("card: %+v", card)
	}
	pg, err := inst.BrowseCatalog(ctx, BrowseQuery{Query: "A & 中文", Page: 2})
	if err != nil || pg.Page != 2 || !pg.HasMore || len(pg.Cards) != 2 || pg.Cards[0].Title != "Test A" || pg.Cards[1].Title != "Test B" || pg.Cards[0].PosterURL != "https://hanime1.me/lazy.jpg" {
		t.Fatalf("catalog: %+v %v", pg, err)
	}
	det, err := inst.Detail(ctx, "321")
	if err != nil || det.Card.Title != "示例" || det.Description != "简介" || det.Card.PosterURL != "https://hanime1.me/p.jpg" {
		t.Fatalf("detail: %+v %v", det, err)
	}
	eps, err := inst.AllEpisodes(ctx, "321")
	if err != nil || len(eps) != 1 || eps[0].Token != "321" {
		t.Fatalf("episodes: %+v %v", eps, err)
	}
	one, err := inst.Episodes(ctx, "321", 0, 20)
	if err != nil || len(one.Episodes) != 1 || one.HasMore || one.TotalCount != 1 {
		t.Fatalf("episode page: %+v %v", one, err)
	}
	res, err := inst.ResolvePlayable(ctx, eps[0].Token, "")
	if err != nil || res.URLKind != "m3u8" || res.ProviderID != "1080p" || res.Headers["Referer"] != "https://hanime1.me/" || len(res.Lines) != 2 || watches.Load() != 1 {
		t.Fatalf("default: %+v %v, %d requests", res, err, watches.Load())
	}
	low, err := inst.ResolvePlayable(ctx, "321", "720p")
	if err != nil || low.URLKind != "mp4" || low.StreamURL != "https://vdownload.hembed.com/m.mp4?a=1&b=2" || watches.Load() != 2 {
		t.Fatalf("preferred: %+v %v, %d requests", low, err, watches.Load())
	}
}

func TestHanimeOnlyPublicMedia(t *testing.T) {
	var calls atomic.Int32
	inst := hanimeInstance(t, func(r *http.Request) (int, string) {
		calls.Add(1)
		if r.URL.Query().Get("v") == "4" {
			return 200, `<meta content="示例" property="og:title"><div id="player-div-wrapper"><script>const source = 'https://vdownload.hembed.com/index.m3u8';</script></div>`
		}
		return 200, `<title>Example</title><video id="player">
   <source src="http://hanime1.me/a.mp4"><source src="https://user:pass@hanime1.me/a.mp4"><source src="https://127.0.0.1/a.mp4"><source src="https://badhembed.com/a.mp4"><source src="https://hanime1.me.evil.invalid/a.mp4"><source src="https://hanime1.me:123/a.mp4"></video>`
	})
	ctx := context.Background()
	for _, id := range []string{"https://example.com/", "1&x=2", "0", "../watch", ""} {
		if _, err := inst.ResolvePlayable(ctx, id, ""); err == nil {
			t.Errorf("accepted ID %q", id)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("sent invalid request")
	}
	if _, err := inst.Detail(ctx, "3"); err == nil {
		t.Fatal("accepted unsafe media URL")
	}
	stream, err := inst.ResolvePlayable(ctx, "4", "")
	if err != nil || stream.StreamURL != "https://vdownload.hembed.com/index.m3u8" {
		t.Fatalf("HLS: %+v %v", stream, err)
	}
}

func TestHanimeSiteErrors(t *testing.T) {
	cases := []struct {
		code       int
		page, want string
	}{
		{403, `<title>Just a moment...</title>`, "官网验证"},
		{403, "", "拒绝访问"}, {451, "", "地区"}, {429, "", "请求过多"},
		{200, `<div id="notice">Not available in your country</div>`, "地区"},
		{200, "", "返回空页面"}, {200, "<title>changed</title>", "没有可识别"},
	}
	for _, tc := range cases {
		inst := hanimeInstance(t, func(*http.Request) (int, string) { return tc.code, tc.page })
		if _, err := inst.HomeFeed(context.Background(), ""); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("expected %q for %d, got %v", tc.want, tc.code, err)
		}
	}
}

func TestHanimeGuestAndLogin(t *testing.T) {
	inst := hanimeInstance(t, func(r *http.Request) (int, string) {
		if r.Header.Get("Cookie") == "example=1" {
			return 200, `<a href="/user/123" id="user-modal-trigger"></a><span id="user-modal-name">Example</span>`
		}
		return 200, `<span id="user-modal-name">Example</span>`
	})
	ctx := context.Background()
	guest, err := inst.AuthStatus(ctx)
	if err != nil || guest.SignedIn || !guest.IsGuest {
		t.Fatalf("guest: %+v %v", guest, err)
	}
	if !UseWebSession(inst, webCookies(func(u *url.URL) ([]*http.Cookie, error) {
		if u.Host != "hanime1.me" {
			t.Errorf("unexpected host %q", u.Host)
		}
		return []*http.Cookie{{Name: "example", Value: "1"}}, nil
	})) {
		t.Fatal("missing same-origin web login")
	}
	account, err := inst.AuthStatus(ctx)
	if err != nil || !account.SignedIn || account.UserID != "123" || account.Nickname != "Example" {
		t.Fatalf("account: %+v %v", account, err)
	}
}

// The two server adapters must keep both signed playback links and media
// transports on the route selected by their own configuration.
func TestHanimeBundleWebRoutes(t *testing.T) {
	reg, err := NewRegistry(RegistryOptions{DisableBuiltin: true, ProxyURL: "http://global.invalid:8000"})
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	if err = reg.RegisterHanimeRoutes(false, ""); err != nil || len(reg.Manifests()) != 0 {
		t.Fatalf("unexpected default routes: %v", err)
	}
	const remoteProxy = "http://media.invalid:8123"
	if err = reg.RegisterHanimeRoutes(true, remoteProxy); err != nil {
		t.Fatal(err)
	}
	if err = reg.Reload(); err != nil {
		t.Fatal(err)
	}
	mediaReq, _ := http.NewRequest(http.MethodGet, "https://vdownload.hembed.com/b.m3u8", nil)
	instances := map[string]Instance{}
	for _, id := range []string{HanimeID, HanimeRemoteID} {
		inst, err := reg.Open(id)
		if err != nil {
			t.Fatal(err)
		}
		instances[id] = inst
		if m := inst.Manifest(); m.HasCapability(CapWebLogin) || m.Network.LoginURL != "" || m.ID != id {
			t.Fatalf("unexpected web credentials in route %q", id)
		}
		host := inst.(*scriptInstance).net
		p, err := host.proxyFor(mediaReq)
		if err != nil || id == HanimeID && p != nil || id == HanimeRemoteID && (p == nil || p.String() != remoteProxy) {
			t.Fatalf("bad route for %s", id)
		}
		host.tr.RegisterProtocol("https", webTransport(func(r *http.Request) (*http.Response, error) {
			if r.Method != http.MethodGet || r.URL.Host != "hanime1.me" || r.URL.Path != "/watch" {
				t.Errorf("unexpected request %s", r.URL)
			}
			content := `<title>Example</title><video id="player"><source src="https://vdownload.hembed.com/` + id + `.mp4"></video>`
			return &http.Response{Request: r, Header: make(http.Header), StatusCode: 200, Body: io.NopCloser(strings.NewReader(content))}, nil
		}))
		if _, err := inst.Detail(context.Background(), "33"); err != nil {
			t.Fatal(err)
		}
	}
	if err = reg.SetProxy("http://other.invalid:1010"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{HanimeID, HanimeRemoteID} {
		p, err := instances[id].(*scriptInstance).net.proxyFor(mediaReq)
		if err != nil || id == HanimeID && p != nil || id == HanimeRemoteID && (p == nil || p.String() != remoteProxy) {
			t.Fatalf("global proxy leaked into %s", id)
		}
		s, err := instances[id].ResolvePlayable(context.Background(), "33", "")
		if err != nil || s.StreamURL != "https://vdownload.hembed.com/"+id+".mp4" {
			t.Fatalf("playback escaped %s: %v", id, err)
		}
	}
}

func TestHanimeBundleMediaRedirects(t *testing.T) {
	var requests atomic.Int32
	inst := hanimeBundleInstance(t)
	if !UseWebSession(inst, webCookies(func(u *url.URL) ([]*http.Cookie, error) {
		t.Errorf("media request tried to access browser session for %s", u.Host)
		return nil, nil
	})) {
		t.Fatal("no web session")
	}
	tr := inst.(*scriptInstance).net.tr
	tr.RegisterProtocol("http", webTransport(func(*http.Request) (*http.Response, error) {
		t.Error("insecure request reached transport")
		return nil, http.ErrNotSupported
	}))
	for _, target := range []string{"http://hanime1.me/not-https", "https://user:pw@hanime1.me/", "https://hanime1.me.bad.invalid/a", "https://127.0.0.1/path", "https://hanime1.me:1234/"} {
		if resp, err := inst.MediaClient().Get(target); err == nil {
			resp.Body.Close()
			t.Errorf("accepted %s", target)
		}
	}
	// The credentials for a same-origin page must not accompany an allowed CDN
	// request, and an allowed CDN response cannot widen the list with Location.
	tr.RegisterProtocol("https", webTransport(func(r *http.Request) (*http.Response, error) {
		requests.Add(1)
		if r.URL.Host != "vdownload.hembed.com" || r.Header.Get("Cookie") != "" {
			t.Errorf("unexpected media request to %s", r.URL.Host)
		}
		return &http.Response{Request: r, Header: http.Header{"Location": {"https://outside.invalid/b"}}, StatusCode: 302, Body: http.NoBody}, nil
	}))
	if resp, err := inst.MediaClient().Get("https://vdownload.hembed.com/a"); err == nil {
		resp.Body.Close()
		t.Fatal("accepted external media redirect")
	}
	if requests.Load() != 1 {
		t.Fatalf("media redirects reached %d transports", requests.Load())
	}
}

func TestHanimeBundleChangedProxyRefreshesDetail(t *testing.T) {
	var calls atomic.Int32
	inst := hanimeInstance(t, func(*http.Request) (int, string) {
		if calls.Add(1) == 1 {
			return 200, `<title>Example</title><video id="player"><source src="/old.mp4"></video>`
		}
		return 200, `<title>Example</title><video id="player"><source src="/new.mp4"></video>`
	})
	ctx := context.Background()
	if _, err := inst.Detail(ctx, "1"); err != nil {
		t.Fatal(err)
	}
	if err := inst.Reconfigure(RuntimeConfig{ProxyURL: "http://other.invalid:8000"}); err != nil {
		t.Fatal(err)
	}
	stream, err := inst.ResolvePlayable(ctx, "1", "")
	if err != nil || stream.StreamURL != "https://hanime1.me/new.mp4" {
		t.Fatalf("route cache stale: %+v %v", stream, err)
	}
}

func TestHanimeCardListNormalSize(t *testing.T) {
	const count = 72
	var html strings.Builder
	for i := 1; i <= count; i++ {
		id := strconv.Itoa(i)
		html.WriteString("<a href=\"/watch?v=" + id + "\"><img src=\"https://vdownload.hembed.com/" + id + ".jpg\"><div class=\"home-rows-videos-title\">示例 " + id + "</div>" + strings.Repeat("<span>文本</span>", 45) + "</a>")
	}
	inst := hanimeInstance(t, func(*http.Request) (int, string) { return 200, html.String() })
	h, err := inst.HomeFeed(context.Background(), "")
	if err != nil || len(h.Sections) != 1 || len(h.Sections[0].Cards) != count {
		t.Fatalf("truncated card list: %v", err)
	}
}
