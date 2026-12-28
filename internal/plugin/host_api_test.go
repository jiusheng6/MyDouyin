package plugin

import (
	"path/filepath"
	"strings"
	"testing"
)

func apiBundle(extra string) Bundle {
	return Bundle{
		ManifestJSON: []byte(`{"id":"site","name":"Site","label":"站点","entry":"plugin.js"` + extra + `}`),
		Files:        map[string][]byte{"plugin.js": []byte(`export function homeFeed() { return { sections: [] } }`)},
	}
}

// A plugin written for a newer interface, or asking the player for something
// it does not know, is refused in words its user can act on, and the version
// installed before stays (#1449).
func TestPluginAPIVersion(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	reg, err := NewRegistry(RegistryOptions{PluginsDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	// Fields this host does not know are left alone, as they always were.
	if _, err := reg.Install(apiBundle(`,"version":"1.0.0","somethingNew":true`)); err != nil {
		t.Fatalf("a manifest without apiVersion: %v", err)
	}
	for extra, want := range map[string]string{
		`,"version":"2.0.0","apiVersion":99`:                               "请先升级 MyDouyin",
		`,"version":"2.0.0","apiVersion":99,"player":{"flow":"spiral"}`:    "请先升级 MyDouyin",
		`,"version":"2.0.0","apiVersion":2,"player":{"fit":"zoom"}`:        "contain、cover",
		`,"version":"2.0.0","apiVersion":2,"player":{"flow":"horizontal"}`: "player.flow",
	} {
		if _, err := reg.Install(apiBundle(extra)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", extra, err, want)
		}
		if m, _ := reg.Manifest("site"); m.Version != "1.0.0" {
			t.Fatalf("%s replaced the installed version with %q", extra, m.Version)
		}
	}
	m, err := reg.Install(apiBundle(`,"version":"2.0.0","apiVersion":2,"player":{"flow":"vertical","fit":"cover","title":"wrap"}`))
	if err != nil || m.Player != (PlayerSpec{Flow: "vertical", Fit: "cover", Title: "wrap"}) {
		t.Fatalf("player = %+v, %v", m.Player, err)
	}

	// One already on disk, after the app went back a version, says so when opened.
	if err := writeFileAtomic0600(filepath.Join(dir, "site", "manifest.json"), apiBundle(`,"apiVersion":99`).ManifestJSON); err != nil {
		t.Fatal(err)
	}
	if err := reg.Reload(); err != nil {
		t.Fatal(err)
	}
	reg.Close()
	if _, err := reg.Open("site"); err == nil || !strings.HasPrefix(err.Error(), "插件「站点」需要插件接口 v99") {
		t.Fatalf("open: %v", err)
	}
}
