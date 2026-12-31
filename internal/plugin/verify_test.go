package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"slices"
	"strings"
	"testing"

	"douyin/internal/media"
)

func loadTestPlugin(t *testing.T, manifestExtra, script string, files map[string][]byte, cfg RuntimeConfig) Instance {
	t.Helper()
	b := apiBundle(manifestExtra)
	b.Files["plugin.js"] = []byte(script)
	for name, data := range files {
		b.Files[name] = data
	}
	inst, err := LoadBundle(b, cfg)
	if err != nil {
		t.Fatalf("load %s: %v", manifestExtra, err)
	}
	t.Cleanup(func() { _ = inst.Close() })
	return inst
}

func failedStep(rep VerifyReport) (name, reason string) {
	for _, st := range rep.Steps {
		if !st.OK {
			return st.Name, st.Error
		}
	}
	return "", ""
}

func testIcon(t *testing.T, corner color.Color) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 128, 128))
	for y := range 128 {
		for x := range 128 {
			c := corner
			if iconRoundRectSDF(float64(x)+0.5, float64(y)+0.5, 0, 0, 128, 128, 128*iconSquircleRadiusRatio) < 0 {
				c = color.NRGBA{R: 20, G: 30, B: 50, A: 255}
			}
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// A plugin that requires a feature this host lacks is not installed; one that
// only would like it is.
func TestPluginRequiresHostFeature(t *testing.T) {
	t.Parallel()
	reg, err := NewRegistry(RegistryOptions{PluginsDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	_, err = reg.Install(apiBundle(`,"requires":["player.v2","holograms.v1"]`))
	if err == nil || !strings.Contains(err.Error(), "holograms.v1") || !strings.Contains(err.Error(), "升级 MyDouyin") {
		t.Fatalf("install = %v, want holograms.v1 named and an upgrade asked for", err)
	}
	if _, ok := reg.Manifest("site"); ok {
		t.Fatal("the refused plugin was installed")
	}
	if _, err := reg.Install(apiBundle(`,"requires":["player.v2"],"optionalFeatures":["holograms.v1"]`)); err != nil {
		t.Fatalf("optionalFeatures blocked the install: %v", err)
	}
}

func TestHostEnvAndSupports(t *testing.T) {
	const script = `export function homeFeed() {
		const ask = ["player.v2", "chapter_notes.v1", "media.h5e", "holograms.v1"].map((f) => host.supports(f));
		return { sections: [{ id: "s", title: JSON.stringify({ env: host.env(), ask }), cards: [] }] };
	}`
	type answer struct {
		Env struct {
			APIVersion  int
			HostVersion string
			Platform    string
			Features    []string
		}
		Ask []bool
	}
	ask := func(inst Instance) (a answer) {
		t.Helper()
		hf, err := inst.HomeFeed(context.Background(), "")
		if err != nil || len(hf.Sections) != 1 {
			t.Fatalf("homeFeed = %+v, %v", hf, err)
		}
		if err := json.Unmarshal([]byte(hf.Sections[0].Title), &a); err != nil {
			t.Fatal(err)
		}
		return a
	}
	t.Cleanup(func() { media.SetH5EDecryptNals(nil) })

	media.SetH5EDecryptNals(nil)
	desktop := loadTestPlugin(t, "", script, nil, RuntimeConfig{})
	a := ask(desktop)
	if a.Env.APIVersion != APIVersion || a.Env.Platform != "desktop" || !slices.IsSorted(a.Env.Features) || !slices.Contains(a.Env.Features, "ui_slots.v1") {
		t.Fatalf("desktop env = %+v", a.Env)
	}
	if !slices.Equal(a.Ask, []bool{true, true, false, false}) {
		t.Fatalf("desktop supports = %v", a.Ask)
	}
	media.SetH5EDecryptNals(func(n [][]byte) ([][]byte, error) { return n, nil })
	if a = ask(desktop); !a.Ask[2] || !slices.Contains(a.Env.Features, "media.h5e") {
		t.Fatalf("media.h5e with a decryptor: %+v", a)
	}

	phone := loadTestPlugin(t, "", script, nil, RuntimeConfig{Platform: "android", HostVersion: "0.4.25"})
	// A proxy change reconfigures without naming the platform again.
	if err := phone.Reconfigure(RuntimeConfig{Direct: true}); err != nil {
		t.Fatal(err)
	}
	a = ask(phone)
	if a.Env.Platform != "android" || a.Env.HostVersion != "0.4.25" || !a.Ask[0] || a.Ask[1] || slices.Contains(a.Env.Features, "chapter_notes.v1") {
		t.Fatalf("android = %+v", a)
	}
}

func TestVerifyCatchesBrokenPackages(t *testing.T) {
	t.Parallel()
	const script = `export function homeFeed() { return { sections: [] } }`
	square := map[string][]byte{"icon.png": testIcon(t, color.White)}
	for _, tc := range []struct {
		extra, script string
		files         map[string][]byte
		step, want    string
	}{
		{extra: `,"card_aspect":"16:9"`, step: "fields", want: "card_aspect"},
		{extra: `,"api_version":2`, step: "fields", want: "api_version"},
		{extra: `,"network":{"allowed_hosts":["a.com"]}`, step: "fields", want: "allowed_hosts"},
		{extra: `,"channels":[{"id":"a","title":"A","kind":"grid","viewOptions":{"max_cols":3}}]`, step: "fields", want: "max_cols"},
		{extra: `,"group":"movies"`, step: "policy", want: "group"},
		{extra: `,"layout":"masonry"`, step: "policy", want: "layout"},
		{extra: `,"network":{"proxyPolicy":"auto"}`, step: "policy", want: "network.proxyPolicy"},
		{extra: `,"channels":[{"id":"a","title":"A","kind":"list"}]`, step: "policy", want: "channels[0].kind"},
		{extra: `,"channels":[{"id":"a","title":"A","kind":"grid","view":"wall"}]`, step: "policy", want: "channels[0].view"},
		{extra: `,"optionalFeatures":["player.v9"]`, step: "policy", want: "player.v9"},
		{extra: `,"network":{"baseUrl":"example.com"}`, step: "policy", want: "network.baseUrl"},
		{extra: `,"capabilities":["home","reader"]`, step: "hooks", want: "readChapter"},
		{extra: `,"capabilities":["home","settings"]`, script: script + `; export function settingsSchema() { return {} }`, step: "hooks", want: "callAction"},
		{extra: `,"iconPng":"icon.png"`, files: square, step: "icon", want: "四角不透明"},
		{extra: `,"iconPng":"missing.png"`, step: "icon", want: "missing.png"},
	} {
		if tc.script == "" {
			tc.script = script
		}
		rep := Verify(context.Background(), loadTestPlugin(t, tc.extra, tc.script, tc.files, RuntimeConfig{}), false)
		if step, reason := failedStep(rep); rep.OK || step != tc.step || !strings.Contains(reason, tc.want) {
			t.Errorf("%s: OK=%v, failed %q: %q; want step %s naming %q", tc.extra, rep.OK, step, reason, tc.step, tc.want)
		}
	}
}

func TestVerifyWarnsWithoutFailing(t *testing.T) {
	t.Parallel()
	inst := loadTestPlugin(t,
		`,"iconPng":"icon.png","homePreload":true,"capabilities":["home"],"network":{"baseUrl":"https://api.site.com","loginUrl":"https://login.site.org/","allowedHosts":["*.other.com"]}`,
		`export function homeFeed() { return { sections: [] } }
		 export function comments() { return {} }`,
		map[string][]byte{"icon.png": testIcon(t, color.Transparent)}, RuntimeConfig{})
	rep := Verify(context.Background(), inst, false)
	if !rep.OK {
		t.Fatalf("report = %+v", rep)
	}
	all := strings.Join(rep.Warnings, "\n")
	for _, want := range []string{"api.site.com", "login.site.org", "comments()", "home_preload.v1"} {
		if !strings.Contains(all, want) {
			t.Errorf("no warning about %s in:\n%s", want, all)
		}
	}
	rep = Verify(context.Background(), loadTestPlugin(t, `,"network":{"allowedHosts":["*"]}`, `export function homeFeed() {}`, nil, RuntimeConfig{}), false)
	if !rep.OK || !strings.Contains(strings.Join(rep.Warnings, "\n"), "含 *") {
		t.Fatalf("allowedHosts *: %+v", rep)
	}
}

func TestVerifyProbeChecksCards(t *testing.T) {
	t.Parallel()
	for feed, want := range map[string]string{
		`{ sections: [{ id: "s", title: "热门", cards: [{ id: "", title: "无名" }] }] }`:                                                                      "没有 id",
		`{ sections: [{ id: "s", title: "热门", cards: [{ id: "1", title: "a", poster_url: "data:image/png;base64,AA" }] }] }`:                              "http://",
		`{ sections: [{ id: "s", title: "热门", cards: [{ id: "1", title: "a" }] }], has_more: true }`:                                                      "next_cursor",
		`{ sections: [{ id: "s", title: "热门", cards: [{ id: "1", title: "a", poster_url: "https://a.com/1.jpg" }] }], has_more: true, next_cursor: "2" }`: "",
	} {
		inst := loadTestPlugin(t, `,"capabilities":["home"]`, `export function homeFeed() { return `+feed+` }`, nil, RuntimeConfig{})
		rep := Verify(context.Background(), inst, true)
		step, reason := failedStep(rep)
		if want == "" && !rep.OK || want != "" && (step != "homeFeed" || !strings.Contains(reason, want)) {
			t.Errorf("%s: failed %q: %q, want %q", feed, step, reason, want)
		}
	}
}

func TestBuiltinPluginsPassVerify(t *testing.T) {
	t.Parallel()
	entries, err := fs.ReadDir(builtinFS, "builtin")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) < 14 {
		t.Fatalf("%d builtin plugins, want at least 14", len(entries))
	}
	for _, de := range entries {
		if de.Name() == "comic" {
			continue // runs in Go, which internal/app's TestCLIPluginVerifyReportsProblems links
		}
		b, ok := BuiltinBundle(de.Name())
		if !ok {
			t.Fatalf("builtin %s missing", de.Name())
		}
		inst, err := LoadBundle(b, RuntimeConfig{})
		if err != nil {
			t.Fatalf("%s: %v", de.Name(), err)
		}
		rep := Verify(context.Background(), inst, false)
		_ = inst.Close()
		if step, reason := failedStep(rep); !rep.OK {
			t.Errorf("%s fails %s: %s", de.Name(), step, reason)
		}
		if strings.Contains(strings.Join(rep.Warnings, "\n"), "没有声明") {
			t.Errorf("%s: %q", de.Name(), rep.Warnings)
		}
	}
}
