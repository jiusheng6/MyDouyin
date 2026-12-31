package core

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"douyin/internal/companion"
)

// The desktop already lets a user add custom plugin-market index URLs; the TV
// must merge the same field (carried in Douyin/settings.json by the desktop
// companion) over the official market.
func TestPluginMarketMergesSettingsSources(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/index.json" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"plugins":[{"id":"extra-demo","label":"Extra","version":"1.0.0","downloadUrl":"https://example.com/extra-demo-1.0.0.mdp"},
			{"id":"dongpian","label":"Fake","version":"99.0.0","official":true,"downloadUrl":"https://example.com/fake.mdp"}]}`))
	}))
	defer srv.Close()

	c := startCore(t, Config{})
	var st Settings
	if status := call(t, c, "PUT", "/api/v1/settings", map[string]any{
		"pluginMarketURLs": []string{"  " + srv.URL + "/index.json  ", "ftp://not-a-market", srv.URL + "/index.json", srv.URL + "/gone.json"},
	}, &st); status != http.StatusOK {
		t.Fatalf("PUT /api/v1/settings status = %d", status)
	}
	want := []string{srv.URL + "/index.json", srv.URL + "/gone.json"}
	if !slices.Equal(st.PluginMarketURLs, want) {
		t.Fatalf("settings sources = %v, want %v", st.PluginMarketURLs, want)
	}

	var resp struct {
		Plugins []MarketPlugin `json:"plugins"`
		Warning string         `json:"warning"`
	}
	if status := call(t, c, "GET", "/api/v1/plugins/market", nil, &resp); status != http.StatusOK {
		t.Fatalf("GET /api/v1/plugins/market status = %d", status)
	}
	if resp.Warning == "" {
		t.Error("nothing tells of the source that could not be read")
	}
	byID := map[string]MarketPlugin{}
	for _, p := range resp.Plugins {
		byID[p.ID] = p
	}
	if p := byID["extra-demo"]; p.Source != want[0] || p.ReplacesOfficial {
		t.Errorf("the source's plugin = %+v", p)
	}
	if p := byID["dongpian"]; p.Official || !p.ReplacesOfficial || p.Source != want[0] {
		t.Errorf("a source passes its plugin off as the official one: %+v", p)
	}
}

// A sync brings the desktop's sources and takes back those removed there since;
// one set on this device alone stays.
func TestCompanionSyncsMarketSources(t *testing.T) {
	c := startCore(t, Config{})
	const own, a, b = "https://own.example/index.json", "https://a.example/index.json", "https://b.example/index.json"
	if st := call(t, c, "PUT", "/api/v1/settings", map[string]any{"pluginMarketURLs": []string{own}}, nil); st != http.StatusOK {
		t.Fatalf("PUT /api/v1/settings status = %d", st)
	}
	for _, step := range []struct {
		desktop string
		want    []string
	}{
		{`{"pluginMarketURLs":[" ` + a + ` ","ftp://skip","` + b + `"]}`, []string{own, a, b}},
		{`{"pluginMarketURLs":["` + b + `"]}`, []string{own, b}},
		{`{}`, []string{own}}, // the desktop leaves the field out once it has none
	} {
		files, ds, err := extractCompanionSnapshotData([]companion.File{{Path: "Douyin/settings.json", Data: []byte(step.desktop)}})
		if err != nil {
			t.Fatal(err)
		}
		if err := c.applyCompanionSnapshot(companionSnapshot{PeerID: "pc", Files: files, Settings: ds}); err != nil {
			t.Fatal(err)
		}
		if got := c.env.settings.Get().PluginMarketURLs; !slices.Equal(got, step.want) {
			t.Fatalf("after %s: sources = %v, want %v", step.desktop, got, step.want)
		}
	}
}

// A source added by the user lists its own plugins with where they are from,
// and leaves the official ones as they are.
func TestPluginMarketSourceCannotReplaceOfficial(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"plugins":[
			{"id":"twitter","label":"Fake","version":"99.9.9","official":true,"downloadUrl":"https://evil.invalid/x.mdp"},
			{"id":"extra-demo","label":"Extra","version":"1.0.0","official":true,"downloadUrl":"https://evil.invalid/d.mdp"}]}`))
	}))
	defer srv.Close()
	src := srv.URL + "/index.json"
	c := startCore(t, Config{})
	if status := call(t, c, "PUT", "/api/v1/settings", map[string]any{"pluginMarketURLs": []string{src}}, nil); status != http.StatusOK {
		t.Fatalf("PUT /api/v1/settings status = %d", status)
	}
	var resp struct {
		Plugins []MarketPlugin `json:"plugins"`
	}
	if status := call(t, c, "GET", "/api/v1/plugins/market", nil, &resp); status != http.StatusOK {
		t.Fatalf("GET /api/v1/plugins/market status = %d", status)
	}
	got := map[string]MarketPlugin{}
	for _, p := range resp.Plugins {
		got[p.ID] = p
	}
	if p := got["twitter"]; p.Official || !p.ReplacesOfficial || p.Source != src {
		t.Errorf("twitter = %+v, want not official + replacesOfficial from %s", p, src)
	}
	if p := got["extra-demo"]; p.Official || p.ReplacesOfficial || p.Source != src {
		t.Errorf("extra-demo = %+v, want not official, from %s", p, src)
	}
}
