package yt

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const pureWebCookie = "SAPISID=abc; __Secure-3PAPISID=third; __Secure-3PSID=four"

func pureWebCookieFn() string { return pureWebCookie }

func TestPureWebRoutesAuthenticatedCallsToWebNotTV(t *testing.T) {
	var sawBearer, sawTVClient bool
	var expectAuth atomic.Bool
	expectAuth.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" && strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			sawBearer = true
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if getPath(body, "context", "client", "clientName") == "TVHTML5" || r.Header.Get("X-YouTube-Client-Name") == "7" {
			sawTVClient = true
		}
		if r.URL.Path == "/youtubei/v1/browse" && expectAuth.Load() {
			if r.Header.Get("Cookie") != pureWebCookie || !strings.Contains(r.Header.Get("Authorization"), "SAPISIDHASH") {
				t.Errorf("browse auth headers = Cookie %q Authorization %q", r.Header.Get("Cookie"), r.Header.Get("Authorization"))
			}
		}
		_, _ = w.Write([]byte(`{"contents":[{"shelfRenderer":{"headerRenderer":{"title":{"simpleText":"订阅更新"}},"content":{"richItemRenderer":{"content":{"videoRenderer":{"videoId":"dQw4w9WgXcQ","title":{"runs":[{"text":"Web Video"}]}}}}}}}]}`))
	}))
	defer srv.Close()

	// PureWeb with browser cookie: browse goes to WEB with cookie.
	c := New(Config{PureWeb: true, ProfileDir: t.TempDir(), BaseURL: srv.URL, HTTPClient: srv.Client(), WebCookies: pureWebCookieFn})
	p, err := c.Subscriptions(context.Background(), "")
	if err != nil || len(p.Items) != 1 || p.Items[0].Title != "Web Video" {
		t.Fatalf("Subscriptions = %+v err=%v (WEB shelf dropped?)", p.Items, err)
	}
	if sawBearer || sawTVClient {
		t.Fatalf("PureWeb hit TV: bearer=%v tvClient=%v", sawBearer, sawTVClient)
	}

	// PureWeb with only TV OAuth token: not signed in, and direct auth call still never uses TV.
	c2 := New(Config{PureWeb: true, ProfileDir: t.TempDir(), BaseURL: srv.URL, HTTPClient: srv.Client()})
	c2.session.OAuth = &oauthToken{AccessToken: "tv-tok", ExpiresAt: time.Now().Add(time.Hour)}
	if c2.HasSession() {
		t.Fatal("PureWeb HasSession should ignore TV OAuth token")
	}
	if _, err := c2.Subscriptions(context.Background(), ""); !errors.Is(err, ErrNeedLogin) {
		t.Fatalf("Subscriptions without web cookie err = %v, want ErrNeedLogin", err)
	}
	expectAuth.Store(false)
	if _, err := c2.postAuthInnerTube(context.Background(), "browse", map[string]any{"browseId": BrowseHome}); err != nil {
		t.Fatal(err)
	}
	if sawBearer || sawTVClient {
		t.Fatalf("PureWeb postAuthInnerTube used TV with OAuth only: bearer=%v tv=%v", sawBearer, sawTVClient)
	}
}

func TestSetWebCookieVerifyPersistReloadAndLogout(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/youtubei/v1/account/accounts_list" && r.URL.Path != "/youtubei/v1/account/account_menu" {
			http.NotFound(w, r)
			return
		}
		hits.Add(1)
		if !strings.Contains(r.Header.Get("Cookie"), "SAPISID=abc") || !strings.Contains(r.Header.Get("Authorization"), "SAPISIDHASH") {
			t.Errorf("account request missing cookie/auth: %v", r.Header)
			_, _ = w.Write([]byte(`{}`))
			return
		}
		_, _ = w.Write([]byte(`{"accountItem":{"accountName":{"simpleText":"Web Alice"},"channelHandle":{"simpleText":"@alice"},"isSelected":true}}`))
	}))
	defer srv.Close()

	dir := t.TempDir()
	c := New(Config{PureWeb: true, ProfileDir: dir, BaseURL: srv.URL, HTTPClient: srv.Client()})
	if c.HasSession() {
		t.Fatal("expected logged out initially")
	}
	acc, err := c.SetWebCookie(context.Background(), "Cookie: "+pureWebCookie)
	if err != nil || acc.Name != "Web Alice" {
		t.Fatalf("SetWebCookie = %+v, %v", acc, err)
	}
	if !c.HasSession() || c.CurrentAccount().Name != "Web Alice" {
		t.Fatalf("after SetWebCookie HasSession=%v account=%+v", c.HasSession(), c.CurrentAccount())
	}
	if _, err := os.Stat(filepath.Join(dir, WebCookieFile)); err != nil {
		t.Fatalf("persisted cookie file missing: %v", err)
	}

	c2 := New(Config{PureWeb: true, ProfileDir: dir, BaseURL: srv.URL, HTTPClient: srv.Client()})
	if !c2.HasSession() || c2.CurrentAccount().Name != "Web Alice" {
		t.Fatalf("reloaded cookie session not restored: %v %+v", c2.HasSession(), c2.CurrentAccount())
	}
	// Cookie-Editor JSON array form.
	if _, err := c2.SetWebCookie(context.Background(), `[{"name":"SAPISID","value":"abc"},{"name":"__Secure-3PAPISID","value":"third"}]`); err != nil {
		t.Fatalf("JSON cookie export rejected: %v", err)
	}
	if err := c2.Logout(); err != nil || c2.HasSession() {
		t.Fatalf("Logout = %v, HasSession=%v", err, c2.HasSession())
	}
	c3 := New(Config{PureWeb: true, ProfileDir: dir, BaseURL: srv.URL, HTTPClient: srv.Client()})
	if c3.HasSession() {
		t.Fatal("web cookie resurrected after logout")
	}

	// Bad cookie is rejected and not persisted.
	badDir := t.TempDir()
	cb := New(Config{PureWeb: true, ProfileDir: badDir, BaseURL: srv.URL, HTTPClient: srv.Client()})
	if _, err := cb.SetWebCookie(context.Background(), "theme=dark"); err == nil {
		t.Fatal("expected error for cookie without SAPISID")
	}
	if cb.HasSession() {
		t.Fatal("rejected cookie must not set session")
	}
}

func TestWatchPureWebUsesMwebPyvAndFallsBackWithoutTV(t *testing.T) {
	t.Run("first candidate MWEB pyv with STS from base.js", func(t *testing.T) {
		var mu sync.Mutex
		var players []map[string]any
		var sawBearer bool
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
				sawBearer = true
			}
			switch r.URL.Path {
			case "/":
				_, _ = w.Write([]byte(`<script>ytcfg.set({"INNERTUBE_CLIENT_VERSION":"2.20261222.00.00","PLAYER_JS_URL":"/s/player/abc/base.js","EVENT_ID":"ev-1"});</script>`))
			case "/s/player/abc/base.js":
				_, _ = w.Write([]byte(`var x = { signatureTimestamp: 20802001 };`))
			case "/youtubei/v1/player":
				if r.Header.Get("X-YouTube-Client-Name") != "2" || r.Header.Get("User-Agent") != mwebUserAgent {
					t.Errorf("MWEB headers: name=%q ua=%q", r.Header.Get("X-YouTube-Client-Name"), r.Header.Get("User-Agent"))
				}
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				players = append(players, body)
				_, _ = w.Write([]byte(playerPlays("mweb", "")))
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		c := New(Config{PureWeb: true, ProfileDir: t.TempDir(), BaseURL: srv.URL, HTTPClient: srv.Client()})
		ws, err := c.Watch(context.Background(), "dQw4w9WgXcQ")
		if err != nil || ws.PlayabilityErr != "" || !strings.HasSuffix(ws.ServerABRURL, "who=mweb") {
			t.Fatalf("Watch = %+v err=%v", ws, err)
		}
		if len(players) != 1 {
			t.Fatalf("player calls = %d, want 1", len(players))
		}
		b := players[0]
		if getPath(b, "context", "client", "clientName") != "MWEB" ||
			getPath(b, "playbackContext", "adPlaybackContext", "pyv") != true ||
			getPath(b, "playbackContext", "contentPlaybackContext", "signatureTimestamp") != float64(20802001) {
			t.Fatalf("MWEB body = %+v", b)
		}
		if ws.TVClient || ws.SABRClient() != 2 || ws.ClientVersion != defaultMwebClientVersion || ws.AccountPending {
			t.Fatalf("session client fields = TV:%v id:%d ver:%s accPending:%v", ws.TVClient, ws.SABRClient(), ws.ClientVersion, ws.AccountPending)
		}
		mh := MediaHeadersFor(ws)
		if mh["User-Agent"] != mwebUserAgent || mh["Origin"] != mwebOrigin || mh["Referer"] != mwebOrigin+"/" {
			t.Fatalf("MediaHeadersFor = %v", mh)
		}
		if sawBearer {
			t.Fatal("PureWeb Watch sent TV Bearer token")
		}
	})

	t.Run("pyv rejected falls back to plain MWEB then WEB without TV", func(t *testing.T) {
		for name, mwebPlainOK := range map[string]bool{"plain mweb works": true, "all mweb fails -> anon web": false} {
			t.Run(name, func(t *testing.T) {
				var sawBearer bool
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
						sawBearer = true
					}
					if r.URL.Path != "/youtubei/v1/player" {
						http.NotFound(w, r)
						return
					}
					var b map[string]any
					_ = json.NewDecoder(r.Body).Decode(&b)
					cn, _ := getPath(b, "context", "client", "clientName").(string)
					pyv := getPath(b, "playbackContext", "adPlaybackContext", "pyv") == true
					switch {
					case cn == "MWEB" && pyv:
						_, _ = w.Write([]byte(`{"playabilityStatus":{"status":"UNPLAYABLE","reason":"pyv rejected"}}`))
					case cn == "MWEB" && mwebPlainOK:
						_, _ = w.Write([]byte(playerPlays("mweb-plain", "")))
					case cn == "WEB":
						_, _ = w.Write([]byte(playerPlays("web-anon", "")))
					default:
						_, _ = w.Write([]byte(`{"playabilityStatus":{"status":"UNPLAYABLE","reason":"no"}}`))
					}
				}))
				defer srv.Close()

				c := New(Config{PureWeb: true, ProfileDir: t.TempDir(), BaseURL: srv.URL, HTTPClient: srv.Client()})
				c.session.OAuth = &oauthToken{AccessToken: "tv-tok", ExpiresAt: time.Now().Add(time.Hour)}
				c.SetSigning(srv.URL+"/s/player/abc/base.js", 20437)

				ws, err := c.Watch(context.Background(), "dQw4w9WgXcQ")
				if err != nil || ws.PlayabilityErr != "" {
					t.Fatalf("Watch err=%v ws=%+v", err, ws)
				}
				wantSuffix, wantID := "who=mweb-plain", 2
				if !mwebPlainOK {
					wantSuffix, wantID = "who=web-anon", 1
				}
				if !strings.HasSuffix(ws.ServerABRURL, wantSuffix) || ws.SABRClient() != wantID || ws.TVClient {
					t.Fatalf("stream url=%q SABRClient=%d TV=%v, want %q client %d", ws.ServerABRURL, ws.SABRClient(), ws.TVClient, wantSuffix, wantID)
				}
				// Renew on poToken rejection must also stay non-TV.
				ws2, err := Renew(context.Background(), c, ws, true)
				if err != nil || ws2.TVClient {
					t.Fatalf("Renew rejected fell back to TV: %+v err=%v", ws2, err)
				}
				if sawBearer {
					t.Fatal("TV Bearer request sent during PureWeb fallback")
				}
			})
		}
	})
}

func TestPureWebWatchDetailAndCommentsCarryCookie(t *testing.T) {
	var cookies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/youtubei/v1/next" {
			http.NotFound(w, r)
			return
		}
		cookies = append(cookies, r.Header.Get("Cookie"))
		_, _ = w.Write([]byte(`{"likeButtonRenderer":{"likeStatus":"LIKE","target":{"videoId":"dQw4w9WgXcQ"}},"subscribeButtonRenderer":{"channelId":"UCchan","subscribed":true}}`))
	}))
	defer srv.Close()

	c := New(Config{PureWeb: true, ProfileDir: t.TempDir(), BaseURL: srv.URL, HTTPClient: srv.Client(), WebCookies: pureWebCookieFn})
	d, err := c.WatchDetail(context.Background(), "dQw4w9WgXcQ", "UCchan", true)
	if err != nil || !d.Liked || !d.Subscribed {
		t.Fatalf("WatchDetail = %+v err=%v, want Liked & Subscribed from WEB next", d, err)
	}
	if _, err := c.Comments(context.Background(), "cont-token-123"); err != nil {
		t.Fatal(err)
	}
	if len(cookies) != 2 || cookies[0] != pureWebCookie || cookies[1] != pureWebCookie {
		t.Fatalf("next requests cookies = %q, want both carry web cookie", cookies)
	}
}

func TestPureWebWatchPrefersCookieMWEBOverAnonymous(t *testing.T) {
	var gotPlayer []string
	var sawBearer bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			sawBearer = true
		}
		if r.URL.Path != "/youtubei/v1/player" {
			http.NotFound(w, r)
			return
		}
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		cn, _ := getPath(b, "context", "client", "clientName").(string)
		if strings.Contains(r.Header.Get("Cookie"), "SAPISID=") {
			if r.Header.Get("Origin") != "https://www.youtube.com" || !strings.HasPrefix(r.Header.Get("Authorization"), "SAPISIDHASH ") {
				t.Errorf("cookie MWEB origin/auth mismatch: origin=%q authPrefix=%.20q", r.Header.Get("Origin"), r.Header.Get("Authorization"))
			}
			gotPlayer = append(gotPlayer, "cookie-"+cn)
			_, _ = w.Write([]byte(playerPlays("cookie-mweb", "")))
			return
		}
		gotPlayer = append(gotPlayer, "anon-"+cn)
		_, _ = w.Write([]byte(playerPlays("anon", "")))
	}))
	defer srv.Close()

	c := New(Config{PureWeb: true, ProfileDir: t.TempDir(), BaseURL: srv.URL, HTTPClient: srv.Client(), WebCookies: pureWebCookieFn})
	c.SetSigning(srv.URL+"/s/player/abc/base.js", 20437)
	ws, err := c.Watch(context.Background(), "dQw4w9WgXcQ")
	if err != nil || ws.PlayabilityErr != "" || !strings.HasSuffix(ws.ServerABRURL, "who=cookie-mweb") {
		t.Fatalf("Watch = %q err=%v playErr=%q", ws.ServerABRURL, err, ws.PlayabilityErr)
	}
	if len(gotPlayer) != 1 || gotPlayer[0] != "cookie-MWEB" {
		t.Fatalf("asked order = %v, want [cookie-MWEB] first", gotPlayer)
	}
	if ws.TVClient || ws.SABRClient() != 2 || !ws.SignedIn || !ws.AccountPending {
		t.Fatalf("session fields TV=%v SABR=%d SignedIn=%v AccPending=%v", ws.TVClient, ws.SABRClient(), ws.SignedIn, ws.AccountPending)
	}
	if sawBearer {
		t.Fatal("cookie MWEB path used TV Bearer token")
	}
}
