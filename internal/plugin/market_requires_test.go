package plugin

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestMarketItemRequires(t *testing.T) {
	i := slices.IndexFunc(SeedMarketItems(), func(it MarketItem) bool { return it.ID == "kanju" })
	if i < 0 || !slices.Equal(SeedMarketItems()[i].Requires, []string{FeatureKit}) {
		t.Fatal("the built-in catalog does not carry the manifest's requires")
	}

	SetHostVersion("0.3.46")
	t.Cleanup(func() { SetHostVersion("") })
	for _, c := range []struct{ name, item, want string }{
		{"supported", `{"id":"p","requires":["kit.v1"],"minAppVersion":"0.3.46"}`, ""},
		{"no requires", `{"id":"p"}`, ""},
		{"later version", `{"id":"p","requires":["kit.v1","kit.v2"],"minAppVersion":"0.3.47"}`, "升级到 v0.3.47 或更高版本"},
		{"version not given", `{"id":"p","requires":["kit.v2"]}`, "请先升级 MyDouyin"},
		{"version this app is past", `{"id":"p","requires":["kit.v2"],"minAppVersion":"0.3.40"}`, "请先升级 MyDouyin"},
	} {
		var it MarketItem
		if err := json.Unmarshal([]byte(c.item), &it); err != nil {
			t.Fatal(err)
		}
		err := it.CheckHost()
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
}

// An index without requires leaves the check to Install, which names the
// feature rather than the module the script failed to import.
func TestInstallChecksHostBeforeCompiling(t *testing.T) {
	r, err := NewRegistry(RegistryOptions{PluginsDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	_, err = r.Install(Bundle{ID: "p", ManifestJSON: []byte(`{"id":"p","label":"示例","entry":"plugin.ts","requires":["kit.v99"]}`),
		Files: map[string][]byte{"plugin.ts": []byte(`import { x } from "mydouyin:kit/nope"; export const homeFeed = x;`)}})
	if err == nil || !strings.Contains(err.Error(), "kit.v99") || strings.Contains(err.Error(), "resolve module") {
		t.Fatalf("install: %v", err)
	}
}
