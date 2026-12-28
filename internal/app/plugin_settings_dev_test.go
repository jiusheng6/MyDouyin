package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeAppDevPlugin(t *testing.T, dir, manifestJSON, scriptTS string) {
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

func TestPluginSettingsModalDeclarativeSchemaAndActions(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv(envPluginDevVar, "")

	devDir := t.TempDir()
	writeAppDevPlugin(t, devDir, `{
		"id": "declcfg",
		"version": "1.0.0",
		"name": "DeclCfg",
		"label": "声明式插件",
		"entry": "plugin.ts",
		"capabilities": ["home", "settings"]
	}`, `
function getState() {
	const raw = host.kvGet("decl_state");
	if (raw) return JSON.parse(raw);
	return {
		hd: false,
		quality: "720p",
		token: "init-token",
		sources: [
			{ id: "s1", title: "一号源", subtitle: "主服务器", badge: "推荐", enabled: true, has_toggle: true, removable: true }
		]
	};
}

function saveState(st: any) {
	host.kvSet("decl_state", JSON.stringify(st));
}

function makeSchema(st: any) {
	return {
		title: "声明式插件配置",
		sections: [
			{
				id: "main",
				title: "偏好与源管理",
				description: "修改后即时生效",
				fields: [
					{ key: "hd", kind: "toggle", label: "开启超清模式", description: "启用后首页切到超清片单", bool_value: st.hd, action_id: "toggle_hd" },
					{
						key: "quality",
						kind: "select",
						label: "默认清晰度",
						value: st.quality,
						action_id: "pick_quality",
						options: [
							{ value: "720p", label: "720P 标清" },
							{ value: "4k", label: "4K 极清" }
						]
					},
					{ key: "token", kind: "text", label: "自定义口令", value: st.token, placeholder: "输入口令", action_id: "save_token", button_label: "保存口令" },
					{ key: "ping", kind: "button", label: "连通性检测", button_label: "立即检测", action_id: "ping_action" },
					{ key: "sources", kind: "list", label: "订阅源列表", action_id: "list_action", items: st.sources }
				]
			}
		]
	};
}

export function settingsSchema() {
	return makeSchema(getState());
}

export function callAction(actionId: string, payload: Record<string, string>) {
	const st = getState();
	let reload = false;
	let message = "";
	if (actionId === "toggle_hd") {
		st.hd = payload.value === "true";
		reload = true;
		message = st.hd ? "超清模式已开启" : "超清模式已关闭";
	} else if (actionId === "pick_quality") {
		st.quality = payload.value || "720p";
		reload = true;
		message = "已切换清晰度：" + st.quality;
	} else if (actionId === "save_token") {
		st.token = payload.value || "";
		message = "口令已更新：" + st.token;
	} else if (actionId === "ping_action") {
		message = "连通性正常";
	} else if (actionId === "list_action") {
		if (payload.op === "remove") {
			st.sources = st.sources.filter((x: any) => x.id !== payload.item_id);
			reload = true;
			message = "已移除订阅源";
		}
	}
	saveState(st);
	return { message, reload, schema: makeSchema(st) };
}

export function homeFeed(_cursor: string) {
	const cached = host.cacheGet("decl_home");
	if (cached) return JSON.parse(cached);
	const st = getState();
	const cardTitle = st.hd ? "超清片单-" + st.quality : "普通片单-" + st.quality;
	const res = {
		sections: [
			{
				id: "sec1",
				title: "首页精选",
				cards: [{ id: "card1", title: cardTitle, playable: true }]
			}
		]
	};
	host.cacheSet("decl_home", JSON.stringify(res));
	return res;
}
`)

	env := newPluginTestEnv(t)
	env.a.pluginDevInterval = 500 * time.Millisecond
	env.a.applyLaunchCLI([]string{"--plugin-dev", devDir})

	env.wait(t, "initial declarative plugin home feed", func() bool {
		return strings.Contains(strings.Join(env.tt.Texts(), "\n"), "普通片单-720p")
	})

	// Clicking "插件设置" opens the declarative modal and loads schema from TS.
	if err := env.tt.Click("插件设置"); err != nil {
		t.Fatalf("could not click 插件设置 button: %v; texts=%q", err, env.tt.Texts())
	}
	env.wait(t, "declarative settings schema rendered", func() bool {
		joined := strings.Join(env.tt.Texts(), "\n")
		return strings.Contains(joined, "声明式插件配置") &&
			strings.Contains(joined, "开启超清模式") &&
			strings.Contains(joined, "4K 极清") &&
			strings.Contains(joined, "一号源")
	})

	// Toggling "开启超清模式" dispatches callAction in TS, updates notice/schema, and triggers feed reload!
	if err := env.tt.Click("开启超清模式开关"); err != nil {
		t.Fatalf("could not click toggle 开启超清模式开关: %v; texts=%q", err, env.tt.Texts())
	}
	env.wait(t, "toggle action notice and reloaded home feed", func() bool {
		p := env.a.activePlugin()
		return p != nil &&
			p.settings.notice == "超清模式已开启" &&
			len(p.homeSections) > 0 &&
			len(p.homeSections[0].Cards) > 0 &&
			p.homeSections[0].Cards[0].Title == "超清片单-720p"
	})

	// Clicking select option "4K 极清" updates quality and reloads feed again.
	if err := env.tt.Click("4K 极清"); err != nil {
		t.Fatalf("could not click select option 4K 极清: %v", err)
	}
	env.wait(t, "select action notice and 4k home feed", func() bool {
		p := env.a.activePlugin()
		return p != nil &&
			p.settings.notice == "已切换清晰度：4k" &&
			len(p.homeSections) > 0 &&
			p.homeSections[0].Cards[0].Title == "超清片单-4k"
	})

	// Updating text field draft and clicking submit button invokes save_token.
	if p := env.a.activePlugin(); p != nil {
		p.settings.drafts["token"] = "my-secret-99"
	}
	env.tt.Frame()
	if err := env.tt.Click("保存口令"); err != nil {
		t.Fatalf("could not click text submit 保存口令: %v", err)
	}
	env.wait(t, "text action notice", func() bool {
		p := env.a.activePlugin()
		return p != nil && p.settings.notice == "口令已更新：my-secret-99"
	})

	// Clicking action button invokes ping_action.
	if err := env.tt.Click("立即检测"); err != nil {
		t.Fatalf("could not click button 立即检测: %v", err)
	}
	env.wait(t, "button action notice", func() bool {
		p := env.a.activePlugin()
		return p != nil && p.settings.notice == "连通性正常"
	})

	// Removing list item updates schema to empty list.
	if err := env.tt.Click("移除"); err != nil {
		t.Fatalf("could not click list item 移除 button: %v", err)
	}
	env.wait(t, "list item removed from schema", func() bool {
		p := env.a.activePlugin()
		return p != nil &&
			p.settings.notice == "已移除订阅源" &&
			strings.Contains(strings.Join(env.tt.Texts(), "\n"), "暂无条目")
	})
}

func TestPluginDevHotReloadOverridesBuiltinAndUpdatesLiveUI(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv(envPluginDevVar, "")

	devDir := t.TempDir()
	writeAppDevPlugin(t, devDir, `{
		"id": "xhs",
		"version": "0.0.1-dev",
		"name": "MyXHSDev",
		"label": "开发版小红书V1",
		"entry": "plugin.ts",
		"capabilities": ["home"]
	}`, `
export function homeFeed(_cursor: string) {
	return {
		sections: [
			{
				id: "dev-sec",
				title: "本地开发推荐",
				cards: [{ id: "card-v1", title: "热重载前卡片V1", playable: true }]
			}
		]
	};
}
`)

	// Verify CLI parsing & RunCLIWithRegistry behavior for --plugin-dev.
	if !strings.Contains(CLIUsage(), "--plugin-dev") {
		t.Fatal("CLIUsage() must document --plugin-dev")
	}
	var out, errBuf bytes.Buffer
	code, handled := RunCLIWithRegistry([]string{"--plugin-dev", devDir}, nil, &out, &errBuf)
	if handled || code != 0 {
		t.Fatalf("--plugin-dev should launch GUI (handled=false, code=0), got handled=%v code=%d stderr=%q", handled, code, errBuf.String())
	}
	cmd, err := ParseCLI([]string{"--plugin-dev=" + devDir, "--plugin-dev", devDir})
	if err != nil || cmd.Kind != cliKindNone || len(cmd.PluginDevDirs) != 2 {
		t.Fatalf("ParseCLI(--plugin-dev) = (%+v, %v)", cmd, err)
	}

	env := newPluginTestEnv(t)
	env.a.pluginDevInterval = 25 * time.Millisecond
	env.a.applyLaunchCLI([]string{"--plugin-dev", devDir})

	// Auto-switched to xhs dev plugin and overrode embedded seed regardless of lower version.
	env.wait(t, "dev xhs V1 loaded in desktop UI", func() bool {
		p := env.a.activePlugin()
		if p == nil || p.id != "xhs" {
			return false
		}
		return p.manifest.Version == "0.0.1-dev" &&
			p.manifest.Label == "开发版小红书V1" &&
			strings.Contains(strings.Join(env.tt.Texts(), "\n"), "热重载前卡片V1")
	})

	// Simulate mid-save invalid syntax: must NOT crash or wipe live UI.
	if err := os.WriteFile(filepath.Join(devDir, "plugin.ts"), []byte(`export function homeFeed( {`), 0o600); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "hot reload compile error toast without crashing", func() bool {
		return strings.Contains(strings.Join(env.tt.Texts(), "\n"), "插件热重载失败")
	})

	// Now save valid V2 manifest.json + plugin.ts on disk and verify live UI hot-reloads.
	writeAppDevPlugin(t, devDir, `{
		"id": "xhs",
		"version": "0.0.1-dev",
		"name": "MyXHSDev",
		"label": "开发版小红书V2",
		"entry": "plugin.ts",
		"capabilities": ["home"]
	}`, `
export function homeFeed(_cursor: string) {
	return {
		sections: [
			{
				id: "dev-sec",
				title: "本地开发推荐",
				cards: [{ id: "card-v2", title: "热重载后卡片V2", playable: true }]
			}
		]
	};
}
`)

	env.wait(t, "live hot-reload updates manifest label and home feed cards", func() bool {
		p := env.a.activePlugin()
		if p == nil || p.id != "xhs" {
			return false
		}
		return p.manifest.Label == "开发版小红书V2" &&
			strings.Contains(strings.Join(env.tt.Texts(), "\n"), "热重载后卡片V2")
	})
}

func TestPluginDevEnvVarLoadsDevDir(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	devDir := t.TempDir()
	writeAppDevPlugin(t, devDir, `{
		"id": "envdev",
		"version": "0.0.1-dev",
		"name": "EnvDev",
		"label": "环境变量开发插件",
		"entry": "plugin.ts",
		"capabilities": ["home"]
	}`, `
export function homeFeed() {
	return { sections: [{ id: "s", title: "Env", cards: [{ id: "c1", title: "环境变量卡片" }] }] };
}
`)
	t.Setenv(envPluginDevVar, devDir)

	env := newPluginTestEnv(t)
	env.a.pluginDevInterval = 500 * time.Millisecond
	env.a.applyLaunchCLI(nil)

	env.wait(t, "MYDOUYIN_PLUGIN_DEV auto-mounted plugin", func() bool {
		p := env.a.activePlugin()
		return p != nil && p.id == "envdev" && strings.Contains(strings.Join(env.tt.Texts(), "\n"), "环境变量卡片")
	})
}
