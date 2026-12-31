package companiond

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"douyin/internal/plugin"
	"douyin/internal/securestore"
)

// A third-party plugin's account is judged by the cookies its manifest names.
func TestThirdPartyPluginAccountByDeclaredCookies(t *testing.T) {
	dir := t.TempDir()
	reg, err := plugin.NewRegistry(plugin.RegistryOptions{PluginsDir: t.TempDir(), DisableBuiltin: true})
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	if _, err := reg.Install(plugin.Bundle{ID: "forum", ManifestJSON: []byte(`{
		"id": "forum", "version": "1.0.0", "name": "Forum", "label": "论坛", "entry": "plugin.js", "capabilities": ["cookie_auth"],
		"network": {"baseUrl": "https://www.example.com", "loginUrl": "https://www.example.com/login"},
		"auth": {"webSign": true, "sessionCookies": ["sid"], "requiredCookies": ["csrf"]}
	}`), Files: map[string][]byte{"plugin.js": []byte("export {};")}}); err != nil {
		t.Fatal(err)
	}
	m := newAccountManagerWithPlugins(dir, nil, accountEndpoints{}, reg)

	view, err := m.Account("forum")
	if err != nil || view.LoggedIn || !strings.Contains(view.CookieHint, "example.com") || !strings.Contains(view.CookieHint, "csrf") {
		t.Fatalf("before = %+v, %v", view, err)
	}
	if _, err := m.ImportCookie(context.Background(), "forum", "sid=a; theme=dark"); err == nil || !strings.Contains(err.Error(), "csrf") {
		t.Fatalf("a login without csrf was taken: %v", err)
	}
	if view, err = m.ImportCookie(context.Background(), "forum", "sid=a; csrf=b"); err != nil || !view.LoggedIn {
		t.Fatalf("import = %+v, %v", view, err)
	}
	const rel = "Douyin/forum-session.json"
	if !m.IsSessionExportable(rel) {
		t.Error("the login is not exported")
	}
	if err := writeAtomic0600(m.sessionAbsPath(platformSpec{relSessionPath: rel}), []byte(`{"is_authenticated":true,"cookies":[{"name":"theme","value":"dark"}]}`)); err != nil {
		t.Fatal(err)
	}
	if view, _ = m.Account("forum"); view.LoggedIn || m.IsSessionExportable(rel) {
		t.Errorf("a session without the declared cookies counts as signed in: %+v", view)
	}
}

// An official plugin's pasted login is checked by the manifest the app ships,
// even where the plugin is not installed, and saved for the domain its requests
// go to.
func TestOfficialPluginCookiesByShippedManifest(t *testing.T) {
	m := newAccountManagerWithPlugins(t.TempDir(), nil, accountEndpoints{}, nil)
	for _, tc := range []struct {
		id, bad, good string
		domains       []string
	}{
		{"twitter", "auth_token=a", "auth_token=a; ct0=b", []string{"x.com", "twitter.com"}},
		{"ins", "csrftoken=a", "sessionid=a", []string{"instagram.com"}},
		{"xhs", `[{"name":"web_session","value":"a","domain":".rednote.com"}]`, `[{"name":"web_session","value":"a","domain":".xiaohongshu.com"}]`, []string{"xiaohongshu.com"}},
		{"zhihu", "d_c0=a", "z_c0=a", []string{"zhihu.com"}},
		{"weread", "wr_vid=1", `[{"name":"wr_vid","value":"1","domain":".weread.qq.com"},{"name":"wr_skey","value":"a","domain":".qq.com"}]`, []string{"weread.qq.com"}},
		{"dongpian", "theme=dark", "ai_movie_session=a", []string{"dongpian.ai"}},
		{"reddit", "loid=a", "token_v2=a", []string{"reddit.com"}},
	} {
		if _, err := m.ImportCookie(context.Background(), tc.id, tc.bad); err == nil {
			t.Errorf("%s: %s was taken for a login", tc.id, tc.bad)
		}
		view, err := m.ImportCookie(context.Background(), tc.id, tc.good)
		if err != nil || !view.LoggedIn || view.CookieHint == "" {
			t.Errorf("%s: import = %+v, %v", tc.id, view, err)
			continue
		}
		raw, err := securestore.ReadFile(m.sessionAbsPath(platformSpec{relSessionPath: "Douyin/" + tc.id + "-session.json"}))
		var saved persistedPluginSession
		if err != nil || json.Unmarshal(raw, &saved) != nil {
			t.Fatalf("%s: session file: %v", tc.id, err)
		}
		var domains []string
		for _, ck := range saved.Cookies {
			if !slices.Contains(domains, ck.Domain) {
				domains = append(domains, ck.Domain)
			}
		}
		if !slices.Equal(domains, tc.domains) {
			t.Errorf("%s: saved for %v, want %v", tc.id, domains, tc.domains)
		}
	}
	if view, _ := m.Account("twitter"); !strings.Contains(view.CookieHint, "需包含 auth_token 与 ct0）") {
		t.Errorf("twitter hint = %q", view.CookieHint)
	}
}
