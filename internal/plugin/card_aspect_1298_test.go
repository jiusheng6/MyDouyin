package plugin

import (
	"context"
	"encoding/json"
	"math"
	"path/filepath"
	"testing"
)

func almostEqual(a, b, eps float64) bool { return math.Abs(a-b) <= eps }

func TestCardAspectParseAndClamp(t *testing.T) {
	t.Parallel()
	cases := []struct {
		raw  string
		want float64
		ok   bool
	}{
		{"4:3", 4.0 / 3.0, true}, {"3:4", 3.0 / 4.0, true}, {"16:9", 16.0 / 9.0, true},
		{"9:16", 9.0 / 16.0, true}, {"1:1", 1.0, true}, {"2:3", 2.0 / 3.0, true},
		{"16/9", 16.0 / 9.0, true}, {"4x3", 4.0 / 3.0, true}, {"3×4", 3.0 / 4.0, true},
		{"portrait", 3.0 / 4.0, true}, {"竖屏", 3.0 / 4.0, true},
		{"landscape", 16.0 / 9.0, true}, {"横屏", 16.0 / 9.0, true},
		{"square", 1.0, true}, {"poster", 0.7, true}, {"1.25", 1.25, true},
		{"1:10", MinCardAspect, true}, {"10:1", MaxCardAspect, true},
		{"0.1", MinCardAspect, true}, {"9.5", MaxCardAspect, true},
		{"", 0, false}, {"0:4", 0, false}, {"4:0", 0, false}, {"-3:4", 0, false},
		{"NaN", 0, false}, {"Inf", 0, false}, {"bad", 0, false}, {"1:2:3", 0, false},
	}
	for _, tc := range cases {
		got, ok := ParseAspectRatio(tc.raw)
		if ok != tc.ok || (ok && !almostEqual(got, tc.want, 1e-4)) {
			t.Errorf("ParseAspectRatio(%q) = (%v, %v), want (%v, %v)", tc.raw, got, ok, tc.want, tc.ok)
		}
	}
}

func TestCardAspectPrecedence(t *testing.T) {
	t.Parallel()
	m := Manifest{CardAspect: "2:3"}
	check := func(name string, got float64, ok bool, want float64, wantOK bool) {
		t.Helper()
		if ok != wantOK || (wantOK && !almostEqual(got, want, 1e-4)) {
			t.Fatalf("%s = (%v, %v), want (%v, %v)", name, got, ok, want, wantOK)
		}
	}
	r, ok := ResolveCardAspect(CatalogCard{ID: "1"}, m)
	check("manifest", r, ok, 2.0/3.0, true)
	r, ok = ResolveCardAspect(CatalogCard{ID: "1"}, Manifest{})
	check("unspecified", r, ok, 0, false)
	r, ok = ResolveCardAspect(CatalogCard{ID: "1"}, m, "", "4:3")
	check("channel > manifest", r, ok, 4.0/3.0, true)
	r, ok = ResolveCardAspect(CatalogCard{ID: "1"}, m, "16:9", "4:3")
	check("page > channel", r, ok, 16.0/9.0, true)
	r, ok = ResolveCardAspect(CatalogCard{ID: "1"}, m, "bad", "4:3")
	check("invalid page falls through", r, ok, 4.0/3.0, true)
	r, ok = ResolveCardAspect(CatalogCard{ID: "2", Width: 1200, Height: 900}, m, "16:9")
	check("card dims > page", r, ok, 4.0/3.0, true)
	r, ok = ResolveCardAspect(CatalogCard{ID: "3", PosterAspect: 1.0, Width: 1200, Height: 900}, m, "16:9")
	check("poster_aspect > dims", r, ok, 1.0, true)
	r, ok = ResolveCardAspect(CatalogCard{ID: "4", Aspect: "3:4", PosterAspect: 1.0}, m, "16:9")
	check("aspect > poster_aspect", r, ok, 0.75, true)
	r, ok = ResolveCardAspect(CatalogCard{ID: "5", CoverAspect: "landscape", Aspect: "3:4"}, m, "4:3")
	check("cover_aspect > aspect", r, ok, 16.0/9.0, true)
}

func TestCardAspectChannelClampAndJSHooks(t *testing.T) {
	t.Parallel()
	ch := ChannelSpec{ID: "videos", Title: "Videos", Kind: "grid", CardAspect: "16:9"}
	if got := ch.ClampCardAspect(CatalogCard{ID: "a"}, Manifest{}, ""); !almostEqual(float64(got), 16.0/9.0, 1e-3) {
		t.Fatalf("channel CardAspect = %v, want 16/9", got)
	}
	if got := ch.ClampCardAspect(CatalogCard{ID: "b", CoverAspect: "1:1"}, Manifest{}, "4:3"); !almostEqual(float64(got), 1.0, 1e-3) {
		t.Fatalf("card override = %v, want 1.0", got)
	}
	if got := ch.ClampCardAspect(CatalogCard{ID: "c"}, Manifest{}, "4:3"); !almostEqual(float64(got), 4.0/3.0, 1e-3) {
		t.Fatalf("page override = %v, want 4/3", got)
	}

	manifestJSON, err := json.Marshal(Manifest{
		ID: "aspect_demo", Name: "AspectDemo", Label: "比例演示", CardAspect: "3:4",
		Capabilities: []string{CapHome, CapCatalog}, Entry: "plugin.js",
		Channels: []ChannelSpec{{ID: "catalog", Title: "分类", Kind: "grid", CardAspect: "4:3"}},
		CatalogFilters: []FilterGroup{{
			Key: "kind", Label: "分类",
			Options: []FilterOption{{Value: "wide", Label: "横版", CardAspect: "16:9"}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	script := `
export function homeFeed() {
  return { sections: [{ id: "s1", title: "横版推荐", card_aspect: "16:9", cards: [
    { id: "h1", title: "Wide" },
    { id: "h2", title: "Square", cover_aspect: "1:1" },
    { id: "h3", title: "Dims", width: 600, height: 800 }
  ]}]};
}
export function browseCatalog() {
  return { page: 1, has_more: false, aspect: "4:3", cards: [
    { id: "c1", title: "Page" }, { id: "c2", title: "Card", aspect: "portrait" }
  ]};
}`
	reg, err := NewRegistry(RegistryOptions{
		PluginsDir: filepath.Join(t.TempDir(), "plugins"), ProfileDir: filepath.Join(t.TempDir(), "profile"), DisableBuiltin: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	if _, err := reg.Install(Bundle{ID: "aspect_demo", ManifestJSON: manifestJSON, Files: map[string][]byte{"plugin.js": []byte(script)}}); err != nil {
		t.Fatal(err)
	}
	inst, err := reg.Open("aspect_demo")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = inst.Close() })
	m := inst.Manifest()
	if m.CardAspect != "3:4" || m.Channels[0].CardAspect != "4:3" || m.CatalogFilters[0].Options[0].CardAspect != "16:9" {
		t.Fatalf("manifest aspect fields lost: %+v", m)
	}
	hf, err := inst.HomeFeed(context.Background(), "")
	if err != nil || len(hf.Sections) != 1 || hf.Sections[0].CardAspect != "16:9" || hf.Sections[0].Cards[1].CoverAspect != "1:1" || hf.Sections[0].Cards[2].Width != 600 {
		t.Fatalf("homeFeed aspect mismatch: %+v err=%v", hf, err)
	}
	bp, err := inst.BrowseCatalog(context.Background(), BrowseQuery{Page: 1})
	if err != nil || bp.Aspect != "4:3" || bp.Cards[1].Aspect != "portrait" {
		t.Fatalf("browseCatalog aspect mismatch: %+v err=%v", bp, err)
	}
}
