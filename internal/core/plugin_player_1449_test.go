package core

import (
	"net/http"
	"testing"

	"douyin/internal/plugin"
)

// A plugin's player block and related works reach the phone through the cards,
// the mode and the detail it already reads (#1449).
func TestPluginPlayerDeclarationReachesClients(t *testing.T) {
	c := startCore(t, Config{})
	if _, err := c.installBundle(plugin.Bundle{
		ManifestJSON: []byte(`{"id":"site","name":"Site","label":"站点","entry":"plugin.js","apiVersion":2,
			"capabilities":["catalog","detail"],"channels":[{"id":"all","title":"全部","kind":"grid"}],
			"player":{"flow":"vertical","fit":"cover","title":"hidden"}}`),
		Files: map[string][]byte{"plugin.js": []byte(`
			export function browseCatalog() { return { cards: [{ id: "a", title: "A" }, { id: "b", title: "B" }], has_more: false } }
			export function detail(id) { return { card: { id, title: "A" }, related: [{ id: "b", title: "B" }] } }
			export function allEpisodes(id) { return [{ id, number: 1, token: id }] }`)},
	}); err != nil {
		t.Fatal(err)
	}
	var modes struct{ Modes []ModeInfo }
	call(t, c, "GET", "/api/v1/modes", nil, &modes)
	var info ModeInfo
	for _, m := range modes.Modes {
		if m.ID == "site" {
			info = m
		}
	}
	if info.Player != (plugin.PlayerSpec{Flow: "vertical", Fit: "cover", Title: "hidden"}) || info.IsVertical {
		t.Fatalf("mode = %+v", info)
	}
	var page FeedPage
	if code := call(t, c, "GET", "/api/v1/modes/site/feed?channel=all", nil, &page); code != http.StatusOK || len(page.Items) != 2 {
		t.Fatalf("feed: HTTP %d %+v", code, page)
	}
	// Vertical play, with the covers still in the shape they had.
	if it := page.Items[0]; !it.IsVertical || it.Aspect == Aspect9x16 {
		t.Fatalf("card = %+v", it)
	}
	var det Detail
	call(t, c, "GET", "/api/v1/modes/site/detail?id=a", nil, &det)
	if len(det.Related) != 1 || det.Related[0].ID != "b" || !det.Related[0].IsVertical {
		t.Fatalf("related = %+v", det.Related)
	}
}
