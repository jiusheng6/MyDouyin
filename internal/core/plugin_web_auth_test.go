package core

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"douyin/internal/companion"
	"douyin/internal/hub"
	"douyin/internal/plugin"
)

const forumManifest = `{
	"id": "forum_test", "version": "1.0.0", "name": "Forum", "label": "论坛", "entry": "plugin.js",
	"capabilities": ["home", "cookie_auth"],
	"channels": [{"id": "home", "title": "首页", "kind": "shelves"}],
	"network": {"baseUrl": "https://www.example.com", "allowedHosts": ["*.example.com"]},
	"auth": {"webSign": true, "loginUrl": "https://www.example.com/login", "sessionCookies": ["sid"], "popupHosts": ["github.com"]}
}`

// A third-party plugin's declared sign-in reaches the apps with GET /modes
// (WebLogins), its script reads the app's platform and version via host.env(),
// and a companion's copy of its session counts only with the declared cookie.
func TestThirdPartyPluginWebAuthAndHostEnv(t *testing.T) {
	t.Cleanup(func() {
		hub.UnregisterSource("forum_test")
		plugin.SetHostPlatform("")
		plugin.SetHostVersion("")
	})
	c := startCore(t, Config{AppVersion: "0.4.22-tv", Platform: plugin.PlatformAndroidTV, HostVersion: "0.4.22"})
	if _, err := c.Plugins().Install(plugin.Bundle{ID: "forum_test", ManifestJSON: []byte(forumManifest), Files: map[string][]byte{
		"plugin.js": []byte(`export function homeFeed() {
			const e = host.env();
			return { sections: [{ id: "s", title: e.platform + " " + e.hostVersion, cards: [{ id: "1", title: "t", poster_url: "https://www.example.com/1.jpg" }] }] };
		}`),
	}}); err != nil {
		t.Fatal(err)
	}

	var got struct{ Modes []ModeInfo }
	if st := call(t, c, "GET", "/api/v1/modes", nil, &got); st != http.StatusOK {
		t.Fatalf("modes status = %d", st)
	}
	found := false
	for _, m := range got.Modes {
		if m.ID == "forum_test" {
			found = true
			if len(m.WebLogins) != 1 || m.WebLogins[0].URL != "https://www.example.com/login" {
				t.Errorf("webLogins = %+v", m.WebLogins)
			}
		}
	}
	if !found {
		t.Fatal("the plugin is not listed")
	}

	var page FeedPage
	if st := call(t, c, "GET", "/api/v1/modes/forum_test/feed?channel=home", nil, &page); st != http.StatusOK || len(page.Shelves) != 1 {
		t.Fatalf("feed = %d, %+v", st, page)
	}
	if got := page.Shelves[0].Title; got != "android_tv 0.4.22" {
		t.Errorf("host.env() = %q, want the platform and version of the config", got)
	}

	const rel = "Douyin/forum_test-session.json"
	dest := filepath.Join(filepath.Dir(c.env.profileDir), filepath.FromSlash(rel))
	for _, tc := range []struct {
		cookie string
		want   bool
	}{{"visitor", false}, {"sid", true}} {
		raw, _ := json.Marshal(map[string]any{"cookies": []map[string]string{{"name": tc.cookie, "value": "v", "domain": "example.com"}}})
		if _, err := c.importFiles([]companion.File{{Path: rel, Data: raw}}); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(dest); (err == nil) != tc.want {
			t.Errorf("session with only %q imported = %v, want %v", tc.cookie, err == nil, tc.want)
		}
	}
}
