package yt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
)

func TestWatchWebFirstEvenWhenGuestCanPlay(t *testing.T) {
	const id = "M7lc1UVf-VE"
	const cfgJSON = `{"INNERTUBE_CLIENT_VERSION":"test","LOGGED_IN":true,"CHANNEL_ID":"UCviewer","VISITOR_DATA":"web-only"}`
	const player = `{"playabilityStatus":{"status":"OK"},"videoDetails":{"videoId":"M7lc1UVf-VE","channelId":"UCauthor"},"streamingData":{"serverAbrStreamingUrl":"https://media.invalid/video"}}`
	var guest, web atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/youtubei/v1/player":
			if r.Header.Get("Cookie") != consentCookie || r.Header.Get("X-Goog-Visitor-Id") == "web-only" {
				t.Error("website identity leaked into guest requests")
			}
			guest.Add(1)
			fmt.Fprint(w, player)
		case "/", "/watch":
			if r.Header.Get("Cookie") != "LOGIN_INFO=fixture" {
				t.Error("missing website credentials")
			}
			fmt.Fprintf(w, "<script>ytcfg.set(%s);</script>", cfgJSON)
			if r.URL.Path == "/watch" {
				web.Add(1)
				fmt.Fprintf(w, "<script>var ytInitialPlayerResponse = %s;</script>", player)
			}
		default:
			t.Errorf("unexpected request to %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	reads := 0
	cfg := Config{BaseURL: srv.URL, HTTPClient: srv.Client(), ProfileDir: t.TempDir(), RequireWebConsent: true,
		WebCookies: func() string { reads++; return "LOGIN_INFO=fixture" }}
	c := New(cfg)
	c.SetSigning("/base.js", 123)
	watch := func(want PlaybackIdentity) {
		t.Helper()
		ws, err := c.Watch(t.Context(), id)
		if err != nil || ws.Identity != want || ws.Detail.ChannelID != "UCauthor" {
			t.Fatalf("wrong watch response, want %q, err=%v", want, err)
		}
		if want == PlaybackWeb && ws.WebChannelID != "UCviewer" || want == PlaybackGuest && ws.WebChannelID != "" {
			t.Fatal("playback must distinguish the signed-in viewer from the author")
		}
	}
	watch(PlaybackGuest)
	if reads != 0 || !c.FastWatchReady() {
		t.Fatal("unapproved web session accessed")
	}
	if _, err := c.EnableWebPlayback(t.Context()); err != nil {
		t.Fatal(err)
	}
	if c.FastWatchReady() {
		t.Fatal("hover could open a signed-in watch page")
	}
	watch(PlaybackWeb)
	if c.visitorData == "web-only" || c.MediaHeaders()["Cookie"] != "" {
		t.Fatal("website data escaped the watch request")
	}
	c = New(cfg)
	c.SetSigning("/base.js", 123)
	watch(PlaybackWeb)
	if err := c.DisableWebPlayback(); err != nil {
		t.Fatal(err)
	}
	watch(PlaybackGuest)
	if reads != 3 || web.Load() != 2 || guest.Load() != 2 {
		t.Fatalf("reads %d web %d guest %d", reads, web.Load(), guest.Load())
	}
}

func TestCheckWebPlaybackAfterRestart(t *testing.T) {
	var response atomic.Value
	response.Store(`"LOGGED_IN":true,"CHANNEL_ID":"UCviewer"`)
	cfg := webPlaybackConfig(t, func() string { return response.Load().(string) })
	reads := 0
	cookie := testWebCookie
	cfg.WebCookies = func() string { reads++; return cookie }
	c := New(cfg)
	if _, _, err := c.CheckWebPlayback(t.Context()); !errors.Is(err, ErrNeedLogin) || reads != 0 {
		t.Fatal("accessed the browser without permission")
	}
	if _, err := c.EnableWebPlayback(t.Context()); err != nil {
		t.Fatal(err)
	}
	c = New(cfg)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := c.CheckWebPlayback(ctx); !errors.Is(err, context.Canceled) || reads != 1 {
		t.Fatal("cancelled check accessed the browser")
	}
	cookie = ""
	if _, id, err := c.CheckWebPlayback(t.Context()); !errors.Is(err, ErrWebSessionUnavailable) || id != PlaybackWebUnknown || !c.WebPlaybackEnabled() {
		t.Fatal("unavailable cookie store discarded consent")
	}
	cookie = testWebCookie
	for _, tc := range []struct {
		reply string
		want  PlaybackIdentity
		err   error
	}{
		{`"LOGGED_IN":true,"CHANNEL_ID":"UCviewer","IS_PREMIUM_SUBSCRIBER":true`, PlaybackPremium, nil},
		{`"LOGGED_IN":false`, PlaybackWebUnknown, ErrWebSignIn},
		{`"LOGGED_IN":true,"CHANNEL_ID":"UCother"`, PlaybackWebUnknown, ErrWebSignIn},
		{`"CHANNEL_ID":"UCviewer"`, PlaybackWebUnknown, nil},
		{`"LOGGED_IN":true,"CHANNEL_ID":"UCviewer"`, PlaybackWeb, nil},
	} {
		response.Store(tc.reply)
		acc, id, err := c.CheckWebPlayback(t.Context())
		if !errors.Is(err, tc.err) || id != tc.want || id != PlaybackWebUnknown && acc.ChannelID != "UCviewer" ||
			id == PlaybackWebUnknown && acc != (Account{}) || !New(cfg).WebPlaybackEnabled() || c.HasSession() {
			t.Fatalf("website verification changed authorization or identity: %q %v", id, err)
		}
	}
}

func TestSavedWebSessionAccountFallback(t *testing.T) {
	var c *Client
	var mode atomic.Int32
	var checks atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != testWebCookie || r.Method != http.MethodGet {
			t.Error("unexpected guest or write request")
		}
		switch r.URL.Path {
		case "/":
			if mode.Load() == 3 {
				if err := c.DisableWebPlayback(); err != nil {
					t.Error(err)
				}
			}
			fmt.Fprint(w, `<script>ytcfg.set({"INNERTUBE_CLIENT_VERSION":"test"});</script>`)
		case "/account":
			checks.Add(1)
			switch mode.Load() {
			case 1:
				http.Redirect(w, r, "/login", http.StatusFound)
			case 2:
				fmt.Fprint(w, `<script>ytcfg.set({"LOGGED_IN":true,"CHANNEL_ID":"UCother"});</script>`)
			default:
				fmt.Fprint(w, `<script>ytcfg.set({"CHANNEL_ID":"UCsaved"});window["ytInitialData"]={"responseContext":{"mainAppWebResponseContext":{"loggedOut":false,"isPremiumSubscriber":true}}};</script>`)
			}
		default:
			t.Error("account check must not follow a login redirect")
		}
	}))
	defer srv.Close()
	cfg := Config{BaseURL: srv.URL, HTTPClient: srv.Client(), ProfileDir: t.TempDir(), RequireWebConsent: true, WebCookies: func() string { return testWebCookie }}
	c = New(cfg)
	if _, err := c.EnableWebPlayback(t.Context()); err != nil {
		t.Fatal(err)
	}
	c = New(cfg)
	if acc, id, err := c.CheckWebPlayback(t.Context()); err != nil || id != PlaybackPremium || acc.ChannelID != "UCsaved" {
		t.Fatal("could not recover an approved session from its account page")
	}
	mode.Store(1)
	if _, id, err := c.CheckWebPlayback(t.Context()); err != nil || id != PlaybackWebUnknown || !c.WebPlaybackEnabled() {
		t.Fatal("unconfirmed login must remain pending")
	}
	mode.Store(2)
	if _, _, err := c.CheckWebPlayback(t.Context()); !errors.Is(err, ErrWebSignIn) {
		t.Fatal("an unexpected channel cannot establish identity")
	}
	mode.Store(3)
	if _, _, err := c.CheckWebPlayback(t.Context()); !errors.Is(err, context.Canceled) || checks.Load() != 4 {
		t.Fatal("account lookup must stop on intervening opt-out")
	}
}

func TestSavedWebSessionColdStart(t *testing.T) {
	var requests atomic.Int32
	cfg := webPlaybackConfig(t, func() string {
		requests.Add(1)
		return `"LOGGED_IN":true,"CHANNEL_ID":"UCviewer"`
	})
	if _, err := New(cfg).EnableWebPlayback(t.Context()); err != nil {
		t.Fatal(err)
	}
	reads := 0
	cfg.WebCookies = func() string {
		reads++
		if reads < 3 {
			return ""
		}
		return testWebCookie
	}
	c := New(cfg)
	acc, id, err := c.CheckWebPlayback(t.Context())
	if err != nil || id != PlaybackWeb || acc.ChannelID != "UCviewer" || reads != 3 || requests.Load() != 2 {
		t.Fatalf("expected local retries followed by one signed request: %q %v reads=%d requests=%d", id, err, reads, requests.Load())
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cfg.WebCookies = func() string { cancel(); return "" }
	if _, _, err := New(cfg).CheckWebPlayback(ctx); !errors.Is(err, context.Canceled) || requests.Load() != 2 {
		t.Fatal("a cancelled check should never fall back to a guest request")
	}
}

func TestAccountChannelVerification(t *testing.T) {
	for _, tc := range []struct{ doc, want string }{
		{`{"activeAccountHeaderRenderer":{"accountName":{"simpleText":"Viewer"}},"navigationEndpoint":{"browseEndpoint":{"browseId":"UCunrelated"}}}`, ""},
		{`{"accountItem":{"accountName":{"simpleText":"First"},"channelId":"UCother"}}`, ""},
		{`{"activeAccountHeaderRenderer":{"accountName":{"simpleText":"Viewer"},"channelId":"UCviewer"}}`, "UCviewer"},
		{`{"accountItemRenderer":{"accountName":{"simpleText":"Viewer"},"isSelected":true,"navigationEndpoint":{"browseEndpoint":{"browseId":"UCviewer"}}}}`, "UCviewer"},
	} {
		var doc map[string]any
		if err := json.Unmarshal([]byte(tc.doc), &doc); err != nil {
			t.Fatal(err)
		}
		a := parseAccountFromDoc(doc)
		if a.ChannelID != tc.want || a.ChannelVerified != (tc.want != "") {
			t.Fatalf("incorrect active channel: %+v", a)
		}
		b, _ := json.Marshal(a)
		var cached Account
		if err := json.Unmarshal(b, &cached); err != nil || cached.ChannelVerified {
			t.Fatal("a saved account cannot establish a fresh channel check")
		}
	}
}

func TestWebIdentityEvidence(t *testing.T) {
	for _, tc := range []struct {
		name      string
		cfg, main map[string]any
		want      PlaybackIdentity
	}{
		{"no status", nil, nil, PlaybackWebUnknown},
		{"logo only", map[string]any{"LOGGED_IN": true}, map[string]any{"shouldShowPremiumLogo": true}, PlaybackWeb},
		{"logged in", nil, map[string]any{"loggedOut": false}, PlaybackWeb},
		{"explicit", map[string]any{"LOGGED_IN": true}, map[string]any{"isPremiumSubscriber": true}, PlaybackPremium},
		{"contradictory", map[string]any{"LOGGED_IN": true, "IS_PREMIUM_SUBSCRIBER": false}, map[string]any{"isPremiumSubscriber": true}, PlaybackWeb},
		{"anonymous", nil, map[string]any{"isPremiumSubscriber": true}, PlaybackWebUnknown},
		{"signed out", map[string]any{"LOGGED_IN": true}, map[string]any{"loggedOut": true, "isPremiumSubscriber": true}, PlaybackWebUnknown},
	} {
		doc := map[string]any{"responseContext": map[string]any{"mainAppWebResponseContext": tc.main}, "browseId": "UCauthor", "videoDetails": map[string]any{"channelId": "UCauthor"}}
		if s := webSessionStatus(tc.cfg, doc); s.identity() != tc.want || s.channel != "" {
			t.Errorf("%s: got %+v", tc.name, s)
		}
	}
}

func TestWatchWebAccountChanged(t *testing.T) {
	for _, tc := range []string{"missing", "logged-out", "different-channel", "redirect", "disable-during-read"} {
		t.Run(tc, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.URL.Path == "/" {
					fmt.Fprint(w, `<script>ytcfg.set({"INNERTUBE_CLIENT_VERSION":"test","LOGGED_IN":true,"CHANNEL_ID":"UCchosen"});</script>`)
					return
				}
				if r.URL.Path != "/watch" || r.Header.Get("Cookie") == "" {
					t.Error("unexpected fallback or credential forwarding")
					return
				}
				if tc == "redirect" {
					http.Redirect(w, r, "/another", 302)
					return
				}
				fmt.Fprintf(w, `<script>ytcfg.set({"INNERTUBE_CLIENT_VERSION":"test","LOGGED_IN":%t,"CHANNEL_ID":"UCother"});var ytInitialPlayerResponse = {"playabilityStatus":{"status":"OK"}};</script>`, tc != "logged-out")
			}))
			defer srv.Close()
			var c *Client
			checking := false
			c = New(Config{BaseURL: srv.URL, HTTPClient: srv.Client(), RequireWebConsent: true, WebCookies: func() string {
				if checking {
					if tc == "disable-during-read" {
						_ = c.DisableWebPlayback()
					}
					if tc == "missing" {
						return ""
					}
				}
				return "LOGIN_INFO=fixture"
			}})
			if _, err := c.EnableWebPlayback(t.Context()); err != nil {
				t.Fatal(err)
			}
			checking = true
			ws, err := c.Watch(t.Context(), "M7lc1UVf-VE")
			want, count := ErrWebSignIn, int32(2)
			if tc == "disable-during-read" {
				want = context.Canceled
				count = 1
			}
			if tc == "missing" {
				want = ErrWebSessionUnavailable
				count = 1
			}
			if ws != nil || !errors.Is(err, want) || calls.Load() != count {
				t.Fatalf("got err=%v, requests=%d", err, calls.Load())
			}
		})
	}
}

func TestWebPlaybackOrigin(t *testing.T) {
	c := New(Config{})
	for _, raw := range []string{"http://www.youtube.com", "https://example.com", "https://www.youtube.com.evil.invalid", "https://user@www.youtube.com", "https://127.0.0.1:4443", defaultBaseURL} {
		u, err := url.Parse(raw)
		if err != nil || c.webOriginAllowed(u) != (raw == defaultBaseURL) {
			t.Errorf("unexpected policy for %q", raw)
		}
	}
}
