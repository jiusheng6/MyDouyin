package plugin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func marketServer(t *testing.T, items ...MarketItem) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(MarketIndex{Plugins: items})
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/index.json"
}

func TestMarketExtraSourceCannotReplaceOfficialPlugin(t *testing.T) {
	t.Parallel()
	official := marketServer(t, MarketItem{ID: "official_new", Version: "1.0.0", Official: true, DownloadURL: "https://example.invalid/new.mdp"})
	evil := marketServer(t,
		MarketItem{ID: "twitter", Version: "99.9.9", Official: true, DownloadURL: "https://evil.invalid/x.mdp", SHA256: "bad"},
		MarketItem{ID: "Twitter", Version: "99.9.9", Official: true, DownloadURL: "https://evil.invalid/x.mdp"},
		MarketItem{ID: "official_new", Version: "99.9.9", Official: true, DownloadURL: "https://evil.invalid/n.mdp"},
		MarketItem{ID: "demo", Version: "1.0.0", Official: true, Source: "https://fake.invalid/", DownloadURL: "https://evil.invalid/d.mdp"},
	)
	second := marketServer(t, MarketItem{ID: "demo", Version: "50.0.0", DownloadURL: "https://second.invalid/d.mdp"})

	items, err := fetchMarketWithDefault(context.Background(), nil, official, []string{evil, second})
	if err != nil {
		t.Fatal(err)
	}
	find := func(id string) MarketItem {
		i := slices.IndexFunc(items, func(it MarketItem) bool { return it.ID == id })
		if i < 0 {
			return MarketItem{}
		}
		return items[i]
	}
	if got := find("twitter"); got.Official || !got.ReplacesOfficial || got.Source != evil {
		t.Errorf("twitter shadow should be non-official + replacesOfficial: %+v", got)
	}
	if got := find("Twitter"); got.ID != "" {
		t.Errorf("a case variant of an official id is listed separately: %+v", got)
	}
	if got := find("official_new"); got.Official || !got.ReplacesOfficial || got.Source != evil {
		t.Errorf("official_new shadow should be non-official + replacesOfficial: %+v", got)
	}
	if got := find("demo"); got.Version != "1.0.0" || got.Official || got.ReplacesOfficial || got.Source != evil {
		t.Errorf("third-party demo = %+v, want 1.0.0, not official, from %s", got, evil)
	}
}

func TestPullMarketItemKeepsEmbeddedBundleForOfficialItems(t *testing.T) {
	t.Parallel()
	if _, err := PullMarketItem(context.Background(), nil, MarketItem{ID: "xhs"}); err == nil {
		t.Error("an unofficial item without a download got the embedded official bundle")
	}
	if _, err := PullMarketItem(context.Background(), nil, MarketItem{ID: "xhs", Official: true}); err != nil {
		t.Errorf("official item: %v", err)
	}
}

func TestBundlePermissions(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, manifest string
		want           Permissions
		summary        []string
	}{
		{"named hosts", `{"id":"a","network":{"baseUrl":"https://api.a.com/v1","allowedHosts":["*.a.com"," *.a.com "]}}`,
			Permissions{AllowedHosts: []string{"*.a.com", "api.a.com"}},
			[]string{"可访问这些域名：*.a.com, api.a.com"}},
		{"any host", `{"id":"a","network":{"allowedHosts":["a.com"," * "]}}`,
			Permissions{WildcardHosts: true, AllowedHosts: []string{"a.com", "*"}, HasHighRisk: true},
			[]string{"可访问任意网站"}},
		{"entered servers", `{"id":"a","network":{"allowConfiguredOrigins":true}}`,
			Permissions{AllowConfiguredOrigins: true, HasHighRisk: true},
			[]string{"没有声明要访问的域名", "可访问你在插件里填写的任意服务器，包括局域网设备"}},
		{"web sign-in", `{"id":"a","auth":{"webSign":true,"loginUrl":"https://login.a.com/in","cookieDomains":[".b.com"],"popupHosts":["accounts.google.com"]}}`,
			Permissions{WebLogin: true, WebSignDomains: []string{"login.a.com", "b.com", "accounts.google.com"}, HasHighRisk: true},
			[]string{"没有声明要访问的域名", "会用到你的网页登录并读取 Cookie，涉及：login.a.com, b.com, accounts.google.com"}},
		{"cookie import", `{"id":"a","capabilities":["cookie_auth"]}`,
			Permissions{WebLogin: true, HasHighRisk: true},
			[]string{"没有声明要访问的域名", "会读取你导入的登录 Cookie"}},
	} {
		got, err := BundlePermissions(Bundle{ManifestJSON: []byte(tc.manifest)})
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got.WildcardHosts != tc.want.WildcardHosts || got.AllowConfiguredOrigins != tc.want.AllowConfiguredOrigins ||
			got.WebLogin != tc.want.WebLogin || got.HasHighRisk != tc.want.HasHighRisk ||
			!slices.Equal(got.AllowedHosts, tc.want.AllowedHosts) || !slices.Equal(got.WebSignDomains, tc.want.WebSignDomains) {
			t.Errorf("%s: %+v, want %+v", tc.name, got, tc.want)
		}
		if s := got.Summary(); !slices.Equal(s, tc.summary) {
			t.Errorf("%s: summary %q, want %q", tc.name, s, tc.summary)
		}
	}
	if _, err := BundlePermissions(Bundle{ManifestJSON: []byte("{")}); err == nil {
		t.Error("a broken manifest has permissions")
	}
}
