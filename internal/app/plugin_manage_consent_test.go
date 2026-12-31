package app

import (
	"archive/zip"
	"bytes"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hub"
	"douyin/internal/plugin"
)

func consentPackage(t *testing.T, id, ver string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range map[string]string{
		"manifest.json": fmt.Sprintf(`{"id":%q,"version":%q,"name":"Demo","label":"示例插件","entry":"plugin.ts",
			"network":{"allowedHosts":["*"],"loginUrl":"https://login.demo.com/"},"capabilities":["home","cookie_auth"]}`, id, ver),
		"plugin.ts": `export async function homeFeed(_c: string) { return { sections: [] }; }`,
	} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// consentApp opens 插件市场 with a source listing demoID at version 1.0.0.
func consentApp(t *testing.T, demoID string) (*app, *ui.Tester, string) {
	t.Helper()
	t.Cleanup(func() { hub.UnregisterSource(hub.Source(demoID)) })
	pkg := consentPackage(t, demoID, "1.0.0")
	var base string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/market.json" {
			fmt.Fprintf(w, `{"plugins":[{"id":%q,"label":"示例插件","version":"1.0.0","official":true,"downloadUrl":%q}]}`, demoID, base+"/demo.mdp")
			return
		}
		_, _ = w.Write(pkg)
	}))
	t.Cleanup(srv.Close)
	base = srv.URL

	settings := filepath.Join(t.TempDir(), "Douyin", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settings), 0o700); err != nil {
		t.Fatal(err)
	}
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 64)})
	a.loadSettings(settings)
	a.proxyURL = "http://127.0.0.1:1"
	t.Cleanup(func() {
		a.pluginsClose()
		if a.pluginReg != nil {
			_ = a.pluginReg.Close()
		}
	})
	a.pluginMarketURLs = []string{base + "/market.json"}
	tt := newTester(a)
	tt.SetSize(1080, 760)
	a.openSettings(settingsPlugins)
	tt.Frame()
	waitPluginCond(t, a, tt, "the source's plugin", func() bool { return !a.pluginMarketLoading && tt.HasText("示例插件") })
	return a, tt, base
}

func TestPluginManageThirdPartyMarketInstallAsksFirst(t *testing.T) {
	t.Parallel()
	const id = "consent_market"
	a, tt, base := consentApp(t, id)
	installed := func() bool { _, ok := a.ensurePluginRegistry().Manifest(id); return ok }
	u, _ := url.Parse(base)
	if !tt.HasText("第三方") || !tt.HasText(u.Host) {
		t.Fatalf("the card does not say where it is from: %q", tt.Texts())
	}

	clickScrolled(t, tt, "一键安装")
	waitPluginCond(t, a, tt, "the permissions", func() bool { return tt.HasText("确认安装") })
	for _, want := range []string{"高风险权限", base + "/market.json", "可访问任意网站", "会用到你的网页登录并读取 Cookie，涉及：login.demo.com"} {
		if !tt.HasText(want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	if installed() {
		t.Fatal("installed before 确认安装")
	}
	clickScrolled(t, tt, "取消")
	tt.Frame()
	if installed() || tt.HasText("确认安装") {
		t.Fatal("取消 did not call the install off")
	}

	clickScrolled(t, tt, "一键安装")
	waitPluginCond(t, a, tt, "the permissions again", func() bool { return tt.HasText("确认安装") })
	clickScrolled(t, tt, "确认安装")
	tt.Frame()
	if !installed() || tt.HasText("确认安装") {
		t.Fatalf("确认安装 did not install: %q", a.toast)
	}
}

func TestPluginManageLinkAndLocalInstallAsksFirst(t *testing.T) {
	t.Parallel()
	const id = "consent_link"
	a, tt, base := consentApp(t, id)
	file := filepath.Join(t.TempDir(), "demo.mdp")
	if err := os.WriteFile(file, consentPackage(t, id, "1.1.0"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct{ from, ver string }{{base + "/demo.mdp", "1.0.0"}, {file, "1.1.0"}} {
		before, _ := a.ensurePluginRegistry().Manifest(id)
		a.pullFromURLInput(step.from)
		waitPluginCond(t, a, tt, "the permissions of "+step.from, func() bool { return tt.HasText("确认安装") })
		if now, _ := a.ensurePluginRegistry().Manifest(id); now.Version != before.Version || !tt.HasText(step.from) {
			t.Fatalf("%s: version %q before 确认安装, texts %q", step.from, now.Version, tt.Texts())
		}
		clickScrolled(t, tt, "确认安装")
		tt.Frame()
		if m, _ := a.ensurePluginRegistry().Manifest(id); m.Version != step.ver {
			t.Fatalf("%s installed %q, want %q (toast %q)", step.from, m.Version, step.ver, a.toast)
		}
	}
}

// A silent update takes official versions alone, and nothing but the official
// market counts as an update of an official plugin.
func TestPluginManageThirdPartyNeverUpdatesSilently(t *testing.T) {
	t.Parallel()
	const id = "consent_update"
	a, tt, base := consentApp(t, id)
	old, err := plugin.BundleFromZipBytes(consentPackage(t, id, "0.9.0"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.applyInstalledBundle(old); err != nil {
		t.Fatal(err)
	}
	if a.pluginUpdateCount() != 1 {
		t.Fatalf("updates = %d, want 1", a.pluginUpdateCount())
	}
	a.autoInstallUpdatablePlugins()
	if a.pluginInstalling[id] {
		t.Fatal("a third-party plugin updates silently")
	}
	a.updateAllPlugins(false)
	waitPluginCond(t, a, tt, "全部更新 asking", func() bool { return a.pluginConsentFor(id) != nil })
	if m, _ := a.ensurePluginRegistry().Manifest(id); m.Version != "0.9.0" {
		t.Fatalf("updated to %q unasked", m.Version)
	}
	a.takePluginConsent(id)

	a.pluginMarketItems = []plugin.MarketItem{{ID: "dongpian", Version: "99.9.9", Source: base, ReplacesOfficial: true, DownloadURL: base + "/demo.mdp"}}
	if n := a.pluginUpdateCount(); n != 0 {
		t.Fatalf("a third-party dongpian counts as %d updates", n)
	}
	// A source's package for another id than its card's is refused.
	a.pullAndInstallMarketItem(plugin.MarketItem{ID: "other", Source: base, DownloadURL: base + "/demo.mdp"})
	waitPluginCond(t, a, tt, "the refusal", func() bool {
		return tt.HasText(fmt.Sprintf("安装插件失败：市场里的 other 下载到的插件包是 %q", id))
	})
	if a.pluginConsentFor("other") != nil {
		t.Fatal("asks to install a package of another id")
	}
}

func TestPluginManagePermissionSummaryHasEnglish(t *testing.T) {
	for _, p := range []plugin.Permissions{
		{},
		{WildcardHosts: true, AllowConfiguredOrigins: true, WebLogin: true},
		{AllowedHosts: []string{"a.com", "*.b.com"}, WebLogin: true, WebSignDomains: []string{"a.com", "b.com"}},
	} {
		for _, line := range p.Summary() {
			if en := english(line); hasHan(en) {
				t.Errorf("%q in English is %q", line, en)
			}
		}
	}
}

// A plugin that needs what a later MyDouyin brings says so on its card, and is
// neither downloaded nor offered as an update (#1902).
func TestPluginMarketSaysWhichVersionAPluginNeeds(t *testing.T) {
	t.Parallel()
	const id = "needs_newer"
	a, tt, base := consentApp(t, id)
	need := func(id, label, ver string) plugin.MarketItem {
		return plugin.MarketItem{ID: id, Label: label, Version: ver, Description: "示例简介", Requires: []string{"kit.v99"},
			MinAppVersion: "99.0.0", Source: base, DownloadURL: base + "/demo.mdp"}
	}
	official := need("dongpian", "懂片帝", "99.9.9")
	official.Official = true
	noVersion := need("needs_unknown", "没写版本的插件", "1.0.0")
	noVersion.MinAppVersion = ""
	a.pluginMarketItems = []plugin.MarketItem{official, need(id, "新能力插件", "1.0.0"), noVersion,
		{ID: "plain", Label: "普通插件", Version: "1.0.0", Description: "示例简介", Source: base, DownloadURL: base + "/demo.mdp"}}
	tt.Frame()
	for _, want := range []string{"需升级", "一键安装", "新版 v99.9.9：需要更高版本客户端（缺少能力 kit.v99，需要 v99.0.0+）", "需要更高版本客户端（缺少能力 kit.v99，需要 v99.0.0+）", "需要更高版本客户端（缺少能力 kit.v99）"} {
		if !tt.HasText(want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	if n := a.pluginUpdateCount(); n != 0 || tt.HasText("有更新") {
		t.Errorf("%d updates offered, one this app cannot run", n)
	}
	if name := os.Getenv("DY_SHOT_1902"); name != "" {
		f, err := os.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	clickScrolled(t, tt, "需升级")
	if want := "插件「新能力插件」需要能力 \"kit.v99\"，当前版本的 MyDouyin 不支持，请先升级到 v99.0.0 或更高版本"; !tt.HasText(want) || a.pluginInstalling[id] {
		t.Errorf("installing %v, want no download and %q in %q", a.pluginInstalling[id], want, tt.Texts())
	}
}
