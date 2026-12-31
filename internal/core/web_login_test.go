package core

import (
	"net/url"
	"slices"
	"strings"
	"testing"

	"douyin/internal/plugin"
)

// The clients show what /modes lists, so a login page lost here is lost on every device.
func TestModesListTheirWebLogins(t *testing.T) {
	c := startCore(t, Config{})
	for _, id := range []string{"twitter", "ins", "xhs", "zhihu", "reddit", "acfun"} {
		b, ok := plugin.BuiltinBundle(id)
		if !ok {
			t.Fatalf("no %s bundle", id)
		}
		if _, err := c.Plugins().Install(b); err != nil {
			t.Fatal(err)
		}
	}
	want := map[Mode][]string{
		ModeDouyin: {"douyin.com"}, ModeTikTok: {"tiktok.com"}, ModeFanqie: {"fanqienovel.com"}, ModeXimalaya: {"ximalaya.com"},
		ModeBili: {"bilibili.com"}, ModeLive: {"huya.com", "douyu.com"}, ModeRenren: {"yichengwlkj.com"},
		"twitter": {"x.com"}, "ins": {"instagram.com"}, "xhs": {"xiaohongshu.com"}, "zhihu": {"zhihu.com"}, "reddit": {"reddit.com"},
		ModeYouTube: {"youtube.com"},
		"weread":    nil, "acfun": nil, ModeHongguo: nil,
	}
	for m, sites := range want {
		var got []string
		for _, l := range c.modeMetaOf(m).WebLogins {
			got = append(got, l.Domains[0])
			u, err := url.Parse(l.URL)
			if err != nil || u.Scheme != "https" || m != ModeYouTube && !strings.HasSuffix("."+u.Hostname(), "."+l.Domains[0]) {
				t.Errorf("%s: %s is not on %s", m, l.URL, l.Domains[0])
			}
			if len(l.SessionCookies) == 0 && l.TokenJS == "" {
				t.Errorf("%s: nothing tells that %s is signed in to", m, l.Domains[0])
			}
		}
		if !slices.Equal(got, sites) {
			t.Errorf("%s signs in on %v, want %v", m, got, sites)
		}
	}
}

// A plugin from the market signs in by what its manifest already had: cookie_auth and a loginUrl.
func TestPluginWebLoginFromItsManifest(t *testing.T) {
	m := plugin.Manifest{ID: "notes", Capabilities: []string{plugin.CapCookieAuth}}
	if got := pluginWebLogins(m); got != nil {
		t.Fatalf("no loginUrl: %+v", got)
	}
	m.Network = plugin.NetworkPolicy{BaseURL: "https://api.notes.com.cn", LoginURL: "https://passport.notes.com.cn/signin"}
	got := pluginWebLogins(m)
	if len(got) != 1 || !slices.Equal(got[0].Domains, []string{"notes.com.cn"}) || len(got[0].SessionCookies) != 0 {
		t.Fatalf("got %+v", got)
	}
	m.Network.LoginURL = "http://passport.notes.com.cn/signin"
	if got := pluginWebLogins(m); got != nil {
		t.Fatalf("plain http: %+v", got)
	}
}

// On a new device no mode has been opened; the ways to sign in must not wait for that.
func TestSignInWaysShowBeforeModeIsOpened(t *testing.T) {
	c := startCore(t, Config{})
	status := func() map[Mode]AuthState {
		var auth struct{ Modes map[Mode]AuthState }
		call(t, c, "GET", "/api/v1/auth/status", nil, &auth)
		return auth.Modes
	}
	before := status()
	if !before[ModeHongguo].CanQR || !before[ModeWeread].CanQR {
		t.Fatalf("no QR login before opening: %+v", before)
	}
	for _, m := range c.allModes() {
		if _, err := c.mode(m); err != nil {
			t.Fatal(err)
		}
	}
	for m, opened := range status() {
		if before[m] != opened {
			t.Errorf("%s: %+v before it is opened, %+v after", m, before[m], opened)
		}
	}
}
