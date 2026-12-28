package core

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"douyin/internal/companion"
	"douyin/internal/plugin"
)

func pluginFiles(id, version, script string) []companion.File {
	return []companion.File{
		{Path: plugin.SyncDir + id + "/manifest.json", Data: []byte(`{"id":"` + id + `","version":"` + version + `","name":"` + id + `","label":"` + id + `","entry":"plugin.ts"}`)},
		{Path: plugin.SyncDir + id + "/plugin.ts", Data: []byte(script)},
	}
}

// A sync installs the computer's own plugins as any install does, says which
// did not take, and later removes only what a sync brought (#1215).
func TestCompanionSyncInstallsTheComputersPlugins(t *testing.T) {
	c := startCore(t, Config{})
	const ok = `export function homeFeed() { return { sections: [] } }`
	sync := func(files ...[]companion.File) syncResult {
		t.Helper()
		var all []companion.File
		for _, f := range files {
			all = append(all, f...)
		}
		res, err := c.applyCompanionFilesLocked("pc", all, companionDesktopSettings{})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	version := func(id string) string {
		m, _ := c.plugins.Manifest(id)
		return m.Version
	}
	if _, err := c.installBundle(plugin.SyncBundles(map[string][]byte{
		plugin.SyncDir + "own/manifest.json": pluginFiles("own", "2.0.0", ok)[0].Data,
		plugin.SyncDir + "own/plugin.ts":     []byte(ok),
	})["own"]); err != nil {
		t.Fatal(err)
	}

	res := sync(pluginFiles("mine", "1.0.0", ok), pluginFiles("own", "1.0.0", ok), pluginFiles("broken", "1.0.0", `export function (`))
	if res.Files != 1 || len(res.SkippedPlugins) != 1 || !strings.HasPrefix(res.SkippedPlugins[0], "broken（") {
		t.Fatalf("sync = %+v", res)
	}
	if version("mine") != "1.0.0" || version("own") != "2.0.0" || version("broken") != "" {
		t.Fatalf("mine %q, own %q, broken %q", version("mine"), version("own"), version("broken"))
	}
	if _, ok := c.parseMode("mine"); !ok {
		t.Fatal("the synced plugin is no mode")
	}
	sync()
	if version("mine") != "" || version("own") != "2.0.0" {
		t.Fatalf("after the computer dropped both: mine %q, own %q", version("mine"), version("own"))
	}
}

func TestInstallPluginFromAZip(t *testing.T) {
	c := startCore(t, Config{})
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range pluginFiles("mine", "1.0.0", `export function homeFeed() { return { sections: [] } }`) {
		w, _ := zw.Create(strings.TrimPrefix(f.Path, plugin.SyncDir)) // in a folder, as a zipped folder is
		_, _ = w.Write(f.Data)
	}
	zw.Close()
	post := func(body []byte) (int, string) {
		req, _ := http.NewRequest("POST", c.Info().APIBaseURL+"/api/v1/plugins", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+c.Info().Token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	code, body := post(buf.Bytes())
	var out struct{ Plugin PluginInfo }
	if err := json.Unmarshal([]byte(body), &out); code != http.StatusOK || err != nil || out.Plugin.ID != "mine" {
		t.Fatalf("install: HTTP %d %s", code, body)
	}
	if code, body := post([]byte(`{"id":"mine","name":"mine"}`)); code != http.StatusBadRequest || !strings.Contains(body, ".zip") {
		t.Fatalf("a lone manifest: HTTP %d %s", code, body)
	}
}
