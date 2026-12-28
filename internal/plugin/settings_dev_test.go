package plugin

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func writeDevPluginFiles(t *testing.T, dir, manifestJSON, scriptTS string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifestJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.ts"), []byte(scriptTS), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestScriptInstanceSettingsSchemaAndCallAction(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeDevPluginFiles(t, dir, `{
		"id": "cfgdemo",
		"version": "1.0.0",
		"name": "CfgDemo",
		"label": "配置示例",
		"entry": "plugin.ts",
		"capabilities": ["home", "settings"]
	}`, `
function getState() {
	const raw = host.kvGet("cfg_state");
	if (raw) return JSON.parse(raw);
	return {
		hd: false,
		region: "cn",
		endpoint: "https://api.example.com",
		sources: [
			{ id: "src1", title: "主线路", subtitle: "低延迟", badge: "官方", enabled: true, has_toggle: true, removable: true },
			{ id: "src2", title: "备用线路", subtitle: "镜像", enabled: false, has_toggle: true, removable: true }
		]
	};
}

function saveState(st: any) {
	host.kvSet("cfg_state", JSON.stringify(st));
}

function buildSchema(st: any) {
	return {
		title: "配置示例设置",
		sections: [
			{
				id: "playback",
				title: "播放与源设置",
				fields: [
					{ key: "hd", kind: "toggle", label: "优先高画质", bool_value: st.hd, action_id: "toggle_hd" },
					{
						key: "region",
						kind: "select",
						label: "内容区域",
						value: st.region,
						action_id: "set_region",
						options: [
							{ value: "cn", label: "大陆" },
							{ value: "global", label: "全球" }
						]
					},
					{ key: "endpoint", kind: "text", label: "接口地址", value: st.endpoint, placeholder: "https://...", action_id: "save_endpoint", button_label: "应用" },
					{ key: "reset", kind: "button", label: "重置配置", button_label: "恢复默认", action_id: "reset_all" },
					{ key: "sources", kind: "list", label: "源列表", action_id: "manage_sources", items: st.sources }
				]
			}
		]
	};
}

export function settingsSchema() {
	return buildSchema(getState());
}

export function callAction(actionId: string, payload: Record<string, string>) {
	const st = getState();
	let reload = false;
	let message = "ok";
	if (actionId === "toggle_hd") {
		st.hd = payload.value === "true";
		reload = true;
		message = st.hd ? "已开启高画质" : "已关闭高画质";
	} else if (actionId === "set_region") {
		st.region = payload.value || "cn";
		reload = true;
		message = "区域已切换为 " + st.region;
	} else if (actionId === "save_endpoint") {
		st.endpoint = payload.value || "";
		message = "接口已保存";
	} else if (actionId === "manage_sources") {
		if (payload.op === "toggle") {
			for (const s of st.sources) {
				if (s.id === payload.item_id) s.enabled = payload.enabled === "true";
			}
			reload = true;
			message = "已切换源状态";
		} else if (payload.op === "remove") {
			st.sources = st.sources.filter((s: any) => s.id !== payload.item_id);
			reload = true;
			message = "已移除源";
		}
	}
	saveState(st);
	return { message, reload, schema: buildSchema(st) };
}

export function homeFeed(_cursor: string) {
	const cached = host.cacheGet("home_v1");
	if (cached) {
		return JSON.parse(cached);
	}
	const st = getState();
	const title = st.hd ? "高画质推荐-" + st.region : "标清推荐-" + st.region;
	const feed = {
		sections: [{ id: "s1", title: "推荐", cards: [{ id: "c1", title, playable: true }] }]
	};
	host.cacheSet("home_v1", JSON.stringify(feed));
	return feed;
}
`)

	inst, err := LoadDir(dir, RuntimeConfig{})
	if err != nil {
		t.Fatalf("LoadDir: %v", err)
	}
	defer inst.Close()

	cfg, ok := inst.(Configurable)
	if !ok {
		t.Fatal("scriptInstance must implement Configurable")
	}

	ctx := context.Background()
	schema, err := cfg.SettingsSchema(ctx)
	if err != nil {
		t.Fatalf("SettingsSchema: %v", err)
	}
	if schema.Title != "配置示例设置" || len(schema.Sections) != 1 || len(schema.Sections[0].Fields) != 5 {
		t.Fatalf("unexpected schema: %+v", schema)
	}

	// Prime the runtime cache via HomeFeed.
	hf1, err := inst.HomeFeed(ctx, "")
	if err != nil {
		t.Fatalf("HomeFeed(1): %v", err)
	}
	if len(hf1.Sections) == 0 || hf1.Sections[0].Cards[0].Title != "标清推荐-cn" {
		t.Fatalf("unexpected initial feed: %+v", hf1)
	}

	// CallAction with reload:true must clear script cache so next HomeFeed reflects new state.
	res, err := cfg.CallAction(ctx, "toggle_hd", map[string]string{"key": "hd", "value": "true"})
	if err != nil {
		t.Fatalf("CallAction(toggle_hd): %v", err)
	}
	if !res.Reload || res.Message != "已开启高画质" || res.Schema == nil || !res.Schema.Sections[0].Fields[0].BoolValue {
		t.Fatalf("unexpected toggle action result: %+v", res)
	}

	hf2, err := inst.HomeFeed(ctx, "")
	if err != nil {
		t.Fatalf("HomeFeed(2): %v", err)
	}
	if len(hf2.Sections) == 0 || hf2.Sections[0].Cards[0].Title != "高画质推荐-cn" {
		t.Fatalf("expected cache invalidated after Reload=true, got %+v", hf2)
	}

	// Verify list item removal via CallAction.
	res2, err := cfg.CallAction(ctx, "manage_sources", map[string]string{"key": "sources", "item_id": "src2", "op": "remove"})
	if err != nil {
		t.Fatalf("CallAction(remove): %v", err)
	}
	if res2.Schema == nil || len(res2.Schema.Sections[0].Fields[4].Items) != 1 {
		t.Fatalf("expected 1 list item after remove, got %+v", res2.Schema)
	}

	// Verify script without settings hooks returns ErrUnsupported.
	plainDir := t.TempDir()
	writeDevPluginFiles(t, plainDir, `{"id":"plain","name":"Plain","label":"Plain","entry":"plugin.ts"}`, `export function homeFeed() { return { sections: [] }; }`)
	plainInst, err := LoadDir(plainDir, RuntimeConfig{})
	if err != nil {
		t.Fatalf("LoadDir(plain): %v", err)
	}
	defer plainInst.Close()
	if _, err := plainInst.(Configurable).SettingsSchema(ctx); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("expected ErrUnsupported for missing settingsSchema, got %v", err)
	}
	if _, err := plainInst.(Configurable).CallAction(ctx, "any", nil); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("expected ErrUnsupported for missing callAction, got %v", err)
	}
}

func TestRegistryDevDirOverridesEmbeddedSeedAndReloadsSafely(t *testing.T) {
	t.Parallel()
	seedM, _, ok := embeddedSeedPlugin("xhs", "")
	if !ok {
		t.Fatal("embedded xhs seed missing")
	}

	pluginsDir := t.TempDir()
	devDir := t.TempDir()

	// Also place an older xhs copy in PluginsDir to confirm DevDirs still wins over both.
	writeDevPluginFiles(t, filepath.Join(pluginsDir, "xhs"), `{
		"id": "xhs",
		"version": "0.1.0",
		"name": "MyXHS",
		"label": "旧版小红书",
		"entry": "plugin.ts"
	}`, `export function homeFeed() { return { sections: [] }; }`)

	writeDevPluginFiles(t, devDir, `{
		"id": "xhs",
		"version": "0.0.1-dev",
		"name": "MyXHSDev",
		"label": "开发版小红书V1",
		"entry": "plugin.ts",
		"capabilities": ["home"]
	}`, `
export function homeFeed() {
	return { sections: [{ id: "dev", title: "开发推荐", cards: [{ id: "c1", title: "DevCardV1" }] }] };
}
`)

	reg, err := NewRegistry(RegistryOptions{
		PluginsDir: pluginsDir,
		DevDirs:    []string{devDir},
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	defer reg.Close()

	m, ok := reg.Manifest("xhs")
	if !ok {
		t.Fatal("expected xhs manifest")
	}
	if m.Version != "0.0.1-dev" || m.Label != "开发版小红书V1" {
		t.Fatalf("dev dir did not override embedded seed (%s): got version=%q label=%q", seedM.Version, m.Version, m.Label)
	}

	inst1, err := reg.Open("xhs")
	if err != nil {
		t.Fatalf("Open(xhs): %v", err)
	}
	hf1, err := inst1.HomeFeed(context.Background(), "")
	if err != nil || len(hf1.Sections) == 0 || hf1.Sections[0].Cards[0].Title != "DevCardV1" {
		t.Fatalf("unexpected dev V1 homeFeed: %+v, err=%v", hf1, err)
	}

	// Mid-save invalid syntax must fail ReloadPluginDir without killing existing running instance!
	if err := os.WriteFile(filepath.Join(devDir, "plugin.ts"), []byte(`export function homeFeed( { broken`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := reg.ReloadPluginDir(devDir); err == nil {
		t.Fatal("expected compile error on broken TS syntax")
	}
	stillInst := reg.Loaded("xhs")
	if stillInst == nil {
		t.Fatal("existing loaded instance was dropped after failed ReloadPluginDir")
	}
	hfStill, err := stillInst.HomeFeed(context.Background(), "")
	if err != nil || hfStill.Sections[0].Cards[0].Title != "DevCardV1" {
		t.Fatalf("existing running instance broken after failed reload: %+v, err=%v", hfStill, err)
	}

	// Valid edit reloads manifest and compiles fresh script.
	writeDevPluginFiles(t, devDir, `{
		"id": "xhs",
		"version": "0.0.1-dev",
		"name": "MyXHSDev",
		"label": "开发版小红书V2",
		"entry": "plugin.ts",
		"capabilities": ["home"]
	}`, `
export function homeFeed() {
	return { sections: [{ id: "dev", title: "开发推荐", cards: [{ id: "c2", title: "DevCardV2" }] }] };
}
`)
	m2, err := reg.ReloadPluginDir(devDir)
	if err != nil {
		t.Fatalf("ReloadPluginDir(V2): %v", err)
	}
	if m2.Label != "开发版小红书V2" {
		t.Fatalf("reloaded label = %q, want 开发版小红书V2", m2.Label)
	}
	inst2, err := reg.Open("xhs")
	if err != nil {
		t.Fatalf("Open(xhs V2): %v", err)
	}
	hf2, err := inst2.HomeFeed(context.Background(), "")
	if err != nil || hf2.Sections[0].Cards[0].Title != "DevCardV2" {
		t.Fatalf("unexpected dev V2 homeFeed: %+v, err=%v", hf2, err)
	}
}

func TestWatchDevDirsDetectsFileChanges(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeDevPluginFiles(t, dir, `{"id":"watchdemo","name":"Watch","label":"Watch","entry":"plugin.ts"}`, `export const v = 1;`)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var changes atomic.Int32
	changedCh := make(chan string, 4)
	done := make(chan struct{})
	go func() {
		defer close(done)
		WatchDevDirs(ctx, []string{dir}, 20*time.Millisecond, func(changedDir string) {
			changes.Add(1)
			select {
			case changedCh <- changedDir:
			default:
			}
		})
	}()

	time.Sleep(45 * time.Millisecond)
	if err := os.WriteFile(filepath.Join(dir, "plugin.ts"), []byte(`export const v = 2;`), 0o600); err != nil {
		t.Fatal(err)
	}

	select {
	case got := <-changedCh:
		if !strings.HasSuffix(got, filepath.Base(dir)) {
			t.Fatalf("unexpected changed dir: %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for WatchDevDirs callback")
	}

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("WatchDevDirs did not stop after ctx cancel")
	}
}
