package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestSettingsPasswordScrubbingSecretStoreKVPersistenceAndRedaction(t *testing.T) {
	t.Parallel()
	pluginDir := t.TempDir()
	profile1 := t.TempDir()
	profile2 := t.TempDir()

	writeDevPluginFiles(t, pluginDir, `{
		"id": "emby_sec_demo",
		"version": "1.0.0",
		"name": "EmbySecDemo",
		"label": "Emby 密钥测试",
		"entry": "plugin.ts",
		"network": {
			"allowConfiguredOrigins": true
		},
		"capabilities": ["settings"]
	}`, `
export function settingsSchema() {
	const token = host.secretGet("api_key") || "";
	const server = host.kvGet("server_url") || "";
	return {
		title: "服务器连接",
		status: token ? "已连接" : "未配置",
		status_tone: token ? "ok" : "warn",
		sections: [{
			id: "conn",
			title: "连接参数",
			fields: [
				{ key: "server_url", kind: "text", label: "地址", value: server, badge: "LAN" },
				// Intentionally return plaintext value on a password field to verify Go-side scrubbing.
				{ key: "api_key", kind: "password", label: "API Key", value: token, badge: token ? "已保存" : "" }
			]
		}]
	};
}

export async function callAction(actionId: string, payload: Record<string, string>) {
	if (actionId === "save") {
		host.kvSet("server_url", payload.server_url || "");
		host.kvSet("__internal_ephemeral", "never-persist");
		host.secretSet("api_key", payload.api_key || "");
		host.secretSet("short_pin", "ab");
		return { message: "saved", reload: true, schema: settingsSchema() };
	}
	if (actionId === "clear_secret") {
		host.secretSet("api_key", "");
		host.secretDelete("short_pin");
		return { message: "cleared", schema: settingsSchema() };
	}
	if (actionId === "clear_kv") {
		host.kvSet("server_url", null);
		return { message: "kv_cleared" };
	}
	if (actionId === "throw_secret") {
		const k = host.secretGet("api_key") || "";
		throw new Error("auth failed with token=" + k);
	}
	if (actionId === "fetch_leak") {
		const k = host.secretGet("api_key") || "";
		host.setPendingOrigins([payload.dead_origin]);
		try {
			await fetch(payload.dead_origin + "/Users?api_key=" + encodeURIComponent(k) + "&raw=" + k);
		} finally {
			host.clearPendingOrigins();
		}
		return { message: "unreachable" };
	}
	return { message: "unknown" };
}
`)

	inst, err := LoadDir(pluginDir, RuntimeConfig{ProfileDir: profile1})
	if err != nil {
		t.Fatalf("LoadDir: %v", err)
	}
	cfg := inst.(Configurable)
	ctx := context.Background()

	const secretVal = "emby_tok_987654321+abc"
	res, err := cfg.CallAction(ctx, "save", map[string]string{
		"server_url": "http://192.168.1.5:8096",
		"api_key":    secretVal,
	})
	if err != nil {
		t.Fatalf("CallAction(save): %v", err)
	}
	if res.Schema == nil {
		t.Fatal("expected schema in CallAction result")
	}
	if res.Schema.Status != "已连接" || res.Schema.StatusTone != "ok" {
		t.Fatalf("unexpected status/tone: %+v", res.Schema)
	}
	pwField := res.Schema.Sections[0].Fields[1]
	if pwField.Kind != SettingKindPassword || pwField.Value != "" || !pwField.HasSecret || pwField.Badge != "已保存" {
		t.Fatalf("password field not scrubbed properly: %+v", pwField)
	}

	schema, err := cfg.SettingsSchema(ctx)
	if err != nil {
		t.Fatalf("SettingsSchema: %v", err)
	}
	if schema.Sections[0].Fields[1].Value != "" || !schema.Sections[0].Fields[1].HasSecret {
		t.Fatalf("SettingsSchema leaked password or lost HasSecret: %+v", schema.Sections[0].Fields[1])
	}

	// Verify 0600 file modes and exclusion of internal __* keys from kv.json.
	secPath := filepath.Join(profile1, "emby_sec_demo-secrets.json")
	kvPath := filepath.Join(profile1, "emby_sec_demo-kv.json")
	for _, p := range []string{secPath, kvPath} {
		info, statErr := os.Stat(p)
		if statErr != nil {
			t.Fatalf("expected persisted file %s: %v", p, statErr)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("file %s mode = %04o, want 0600", p, perm)
		}
	}
	kvRaw, err := os.ReadFile(kvPath)
	if err != nil {
		t.Fatalf("ReadFile(kv): %v", err)
	}
	if strings.Contains(string(kvRaw), "__internal_ephemeral") {
		t.Fatalf("internal __* key leaked into kv.json: %s", string(kvRaw))
	}

	// Verify secret redaction in thrown JS errors, fetch errors, and ScrubSecrets helper.
	_, throwErr := cfg.CallAction(ctx, "throw_secret", nil)
	if throwErr == nil {
		t.Fatal("expected throw_secret to error")
	}
	if strings.Contains(throwErr.Error(), secretVal) || !strings.Contains(throwErr.Error(), "[REDACTED]") {
		t.Fatalf("JS exception did not redact secret: %q", throwErr.Error())
	}

	// Allocate and immediately close a local port so fetch produces a real transport
	// *url.Error containing the full request URL with the secret query params.
	deadSrv := httptest.NewServer(http.NotFoundHandler())
	deadOrigin := deadSrv.URL
	deadSrv.Close()

	_, fetchErr := cfg.CallAction(ctx, "fetch_leak", map[string]string{"dead_origin": deadOrigin})
	if fetchErr == nil {
		t.Fatal("expected fetch_leak to error")
	}
	if strings.Contains(fetchErr.Error(), secretVal) || strings.Contains(fetchErr.Error(), url.QueryEscape(secretVal)) {
		t.Fatalf("fetch error leaked secret: %q", fetchErr.Error())
	}
	if !strings.Contains(fetchErr.Error(), "[REDACTED]") {
		t.Fatalf("expected fetch transport error to contain [REDACTED], got: %q", fetchErr.Error())
	}

	scrubbed := ScrubSecrets(inst, "header X-Emby-Token="+secretVal+" pin=ab")
	if strings.Contains(scrubbed, secretVal) || !strings.Contains(scrubbed, "[REDACTED]") || !strings.Contains(scrubbed, "pin=ab") {
		t.Fatalf("ScrubSecrets unexpected output: %q", scrubbed)
	}

	// Close and reload from disk to verify persistence across app restart.
	if err := inst.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	reloaded, err := LoadDir(pluginDir, RuntimeConfig{ProfileDir: profile1})
	if err != nil {
		t.Fatalf("LoadDir reload: %v", err)
	}
	defer reloaded.Close()

	reloadedSchema, err := reloaded.(Configurable).SettingsSchema(ctx)
	if err != nil {
		t.Fatalf("reloaded SettingsSchema: %v", err)
	}
	if reloadedSchema.Sections[0].Fields[0].Value != "http://192.168.1.5:8096" {
		t.Fatalf("KV did not persist across reload: %+v", reloadedSchema.Sections[0].Fields[0])
	}
	if reloadedSchema.Sections[0].Fields[1].Value != "" || !reloadedSchema.Sections[0].Fields[1].HasSecret {
		t.Fatalf("Secret did not persist or leaked across reload: %+v", reloadedSchema.Sections[0].Fields[1])
	}

	// Reconfigure to a fresh ProfileDir must drop old profile state.
	if err := reloaded.Reconfigure(RuntimeConfig{ProfileDir: profile2}); err != nil {
		t.Fatalf("Reconfigure(profile2): %v", err)
	}
	p2Schema, err := reloaded.(Configurable).SettingsSchema(ctx)
	if err != nil {
		t.Fatalf("SettingsSchema(profile2): %v", err)
	}
	if p2Schema.Sections[0].Fields[0].Value != "" || p2Schema.Sections[0].Fields[1].HasSecret {
		t.Fatalf("expected clean state after Reconfigure to profile2, got %+v", p2Schema)
	}

	// Reconfigure back to profile1, then delete secrets & KV and verify files are removed.
	if err := reloaded.Reconfigure(RuntimeConfig{ProfileDir: profile1}); err != nil {
		t.Fatalf("Reconfigure(profile1): %v", err)
	}
	if _, err := reloaded.(Configurable).CallAction(ctx, "clear_secret", nil); err != nil {
		t.Fatalf("clear_secret: %v", err)
	}
	if _, err := os.Stat(secPath); !os.IsNotExist(err) {
		t.Fatalf("expected empty secrets file to be removed, stat err=%v", err)
	}
	if _, err := reloaded.(Configurable).CallAction(ctx, "clear_kv", nil); err != nil {
		t.Fatalf("clear_kv: %v", err)
	}
	if _, err := os.Stat(kvPath); !os.IsNotExist(err) {
		t.Fatalf("expected empty kv file to be removed, stat err=%v", err)
	}
}

func TestConfiguredOriginsSSRFGuardsPendingTransactionsAndRegistryLookup(t *testing.T) {
	t.Parallel()

	var unauthHits atomic.Int32
	srvUnauth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		unauthHits.Add(1)
		_, _ = io.WriteString(w, `{"server":"unauth"}`)
	}))
	defer srvUnauth.Close()

	srvAuth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"server":"auth"}`)
		case "/redir-same":
			http.Redirect(w, r, "/ok", http.StatusFound)
		case "/redir-unauth":
			http.Redirect(w, r, srvUnauth.URL+"/secret", http.StatusFound)
		case "/redir-meta-v4":
			http.Redirect(w, r, "http://169.254.169.254/latest/meta-data", http.StatusFound)
		case "/redir-meta-ali":
			http.Redirect(w, r, "http://100.100.100.200/latest/meta-data", http.StatusFound)
		case "/redir-meta-v6":
			http.Redirect(w, r, "http://[fd00:ec2::254]/latest/meta-data", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srvAuth.Close()

	// 1. Plugin without allowConfiguredOrigins must reject origin mutation calls.
	disallowedDir := t.TempDir()
	writeDevPluginFiles(t, disallowedDir, `{
		"id": "no_dyn_origins",
		"name": "NoDyn",
		"label": "NoDyn",
		"entry": "plugin.ts",
		"capabilities": ["settings"]
	}`, `
export function callAction(actionId: string) {
	if (actionId === "set") host.setConfiguredOrigins(["http://192.168.1.5:8096"]);
	if (actionId === "pending") host.setPendingOrigins(["http://192.168.1.5:8096"]);
	return { message: "ok" };
}
`)
	disallowedInst, err := LoadDir(disallowedDir, RuntimeConfig{})
	if err != nil {
		t.Fatalf("LoadDir(disallowed): %v", err)
	}
	defer disallowedInst.Close()
	if _, err := disallowedInst.(Configurable).CallAction(context.Background(), "set", nil); err == nil {
		t.Fatal("expected setConfiguredOrigins to fail when allowConfiguredOrigins is false")
	}
	if _, err := disallowedInst.(Configurable).CallAction(context.Background(), "pending", nil); err == nil {
		t.Fatal("expected setPendingOrigins to fail when allowConfiguredOrigins is false")
	}

	// 2. Plugin with allowConfiguredOrigins enabled.
	pluginsDir := t.TempDir()
	profileDir := t.TempDir()
	embyDir := filepath.Join(pluginsDir, "emby_dyn")
	writeDevPluginFiles(t, embyDir, `{
		"id": "emby_dyn",
		"version": "1.0.0",
		"name": "EmbyDyn",
		"label": "Emby 动态源",
		"entry": "plugin.ts",
		"network": {
			"allowConfiguredOrigins": true
		},
		"capabilities": ["settings"]
	}`, `
export async function callAction(actionId: string, payload: Record<string, string>) {
	if (actionId === "set_origins") {
		const list = payload.origins ? payload.origins.split(",") : [];
		host.setConfiguredOrigins(list);
		return { message: JSON.stringify(host.configuredOrigins()) };
	}
	if (actionId === "set_pending") {
		const list = payload.origins ? payload.origins.split(",") : [];
		host.setPendingOrigins(list);
		return { message: JSON.stringify(host.configuredOrigins()) };
	}
	if (actionId === "clear_pending") {
		host.clearPendingOrigins();
		return { message: "cleared" };
	}
	if (actionId === "fetch") {
		const resp = await fetch(payload.url);
		return { message: await resp.text() };
	}
	return { message: "unknown" };
}
`)

	reg, err := NewRegistry(RegistryOptions{
		PluginsDir:     pluginsDir,
		ProfileDir:     profileDir,
		DisableBuiltin: true,
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	defer reg.Close()

	inst, err := reg.Open("emby_dyn")
	if err != nil {
		t.Fatalf("Open(emby_dyn): %v", err)
	}
	cfg := inst.(Configurable)
	ctx := context.Background()

	// Canonicalization & default port stripping.
	res, err := cfg.CallAction(ctx, "set_origins", map[string]string{
		"origins": "HTTP://192.168.1.5:80/,https://Emby.Local:443/emby,http://[::1]:80," + srvAuth.URL,
	})
	if err != nil {
		t.Fatalf("set_origins valid: %v", err)
	}
	var gotOrigins []string
	if err := json.Unmarshal([]byte(res.Message), &gotOrigins); err != nil {
		t.Fatalf("unmarshal origins: %v (%s)", err, res.Message)
	}
	wantOrigins := []string{"http://192.168.1.5", "https://emby.local", "http://[::1]", srvAuth.URL}
	if len(gotOrigins) != len(wantOrigins) {
		t.Fatalf("origins = %v, want %v", gotOrigins, wantOrigins)
	}
	for i := range wantOrigins {
		if gotOrigins[i] != wantOrigins[i] {
			t.Fatalf("origins[%d] = %q, want %q", i, gotOrigins[i], wantOrigins[i])
		}
	}

	// Verify 0600 mode on persisted origins file.
	originsPath := filepath.Join(profileDir, "emby_dyn-origins.json")
	info, err := os.Stat(originsPath)
	if err != nil {
		t.Fatalf("stat origins file: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("origins file mode = %04o, want 0600", info.Mode().Perm())
	}

	// Metadata and blocked literal IPs must be rejected at registration time.
	for _, bad := range []string{
		"http://169.254.169.254",
		"http://169.254.169.254:80",
		"http://100.100.100.200:8080",
		"http://[fd00:ec2::254]:80",
		"http://0.0.0.0:8096",
		"http://255.255.255.255:8096",
		"http://[fe80::1]:8096",
		"http://224.0.0.1:8096",
		"ftp://192.168.1.5:21",
		"http://user:pass@192.168.1.5:8096",
	} {
		if _, err := cfg.CallAction(ctx, "set_origins", map[string]string{"origins": bad}); err == nil {
			t.Fatalf("expected setConfiguredOrigins(%q) to fail", bad)
		}
		if _, err := cfg.CallAction(ctx, "set_pending", map[string]string{"origins": bad}); err == nil {
			t.Fatalf("expected setPendingOrigins(%q) to fail", bad)
		}
	}

	// Authorized origin & same-origin redirect must succeed.
	if r, err := cfg.CallAction(ctx, "fetch", map[string]string{"url": srvAuth.URL + "/ok"}); err != nil || !strings.Contains(r.Message, `"auth"`) {
		t.Fatalf("authorized fetch failed: res=%+v err=%v", r, err)
	}
	if r, err := cfg.CallAction(ctx, "fetch", map[string]string{"url": srvAuth.URL + "/redir-same"}); err != nil || !strings.Contains(r.Message, `"auth"`) {
		t.Fatalf("same-origin redirect failed: res=%+v err=%v", r, err)
	}

	// Unconfigured port on loopback, unconfigured private IP, and cross-origin/metadata redirects must all fail.
	blockedURLs := []string{
		srvUnauth.URL + "/secret",
		"http://192.168.250.99:8096/System/Info",
		srvAuth.URL + "/redir-unauth",
		srvAuth.URL + "/redir-meta-v4",
		srvAuth.URL + "/redir-meta-ali",
		srvAuth.URL + "/redir-meta-v6",
	}
	for _, u := range blockedURLs {
		if _, err := cfg.CallAction(ctx, "fetch", map[string]string{"url": u}); err == nil {
			t.Fatalf("expected blocked fetch for %q to fail", u)
		}
	}
	if unauthHits.Load() != 0 {
		t.Fatalf("unauthorized server was hit %d times, want 0", unauthHits.Load())
	}

	// MediaClient must also enforce origin & metadata redirect blocks.
	for _, u := range []string{srvUnauth.URL + "/secret", srvAuth.URL + "/redir-unauth", srvAuth.URL + "/redir-meta-v4"} {
		if resp, err := inst.MediaClient().Get(u); err == nil {
			resp.Body.Close()
			t.Fatalf("expected MediaClient().Get(%q) to be blocked", u)
		}
	}
	if unauthHits.Load() != 0 {
		t.Fatalf("unauthorized server was hit %d times via MediaClient, want 0", unauthHits.Load())
	}

	// Transactional setPendingOrigins -> probe -> clearPendingOrigins leaves committed origins intact.
	if _, err := cfg.CallAction(ctx, "set_pending", map[string]string{"origins": srvUnauth.URL}); err != nil {
		t.Fatalf("set_pending: %v", err)
	}
	if r, err := cfg.CallAction(ctx, "fetch", map[string]string{"url": srvUnauth.URL + "/probe"}); err != nil || !strings.Contains(r.Message, `"unauth"`) {
		t.Fatalf("pending origin probe failed: res=%+v err=%v", r, err)
	}
	if _, err := cfg.CallAction(ctx, "clear_pending", nil); err != nil {
		t.Fatalf("clear_pending: %v", err)
	}
	if _, err := cfg.CallAction(ctx, "fetch", map[string]string{"url": srvUnauth.URL + "/probe-after-clear"}); err == nil {
		t.Fatal("expected fetch to pending origin to fail after clearPendingOrigins")
	}
	if unauthHits.Load() != 1 {
		t.Fatalf("unauthHits = %d, want 1 (only during pending probe)", unauthHits.Load())
	}

	// DNS resolution to metadata IPs must be blocked even for a configured domain name.
	if _, err := cfg.CallAction(ctx, "set_origins", map[string]string{
		"origins": srvAuth.URL + ",http://rebind-meta.example:8096",
	}); err != nil {
		t.Fatalf("set_origins(rebind-meta): %v", err)
	}
	si := inst.(*scriptInstance)
	for _, metaIP := range []string{"169.254.169.254", "100.100.100.200", "fd00:ec2::254"} {
		ip := netip.MustParseAddr(metaIP)
		si.net.mu.Lock()
		si.net.lookupNetIP = func(context.Context, string, string) ([]netip.Addr, error) {
			return []netip.Addr{ip}, nil
		}
		si.net.mu.Unlock()
		if _, err := cfg.CallAction(ctx, "fetch", map[string]string{"url": "http://rebind-meta.example:8096/System/Info"}); err == nil {
			t.Fatalf("expected DNS resolution to %s to be blocked", metaIP)
		}
	}

	// Verify OriginAuthorizer and Registry.IsConfiguredOrigin (both loaded and cold-unopened).
	authURL, _ := url.Parse(srvAuth.URL + "/Items/1/Images/Primary")
	unauthURL, _ := url.Parse(srvUnauth.URL + "/Items/1/Images/Primary")
	metaURL, _ := url.Parse("http://169.254.169.254/latest/meta-data")
	if !inst.(OriginAuthorizer).IsConfiguredOrigin(authURL) {
		t.Fatal("OriginAuthorizer should authorize configured origin")
	}
	if inst.(OriginAuthorizer).IsConfiguredOrigin(unauthURL) || inst.(OriginAuthorizer).IsConfiguredOrigin(metaURL) {
		t.Fatal("OriginAuthorizer must reject unconfigured and metadata origins")
	}
	if !reg.IsConfiguredOrigin("emby_dyn", authURL) || reg.IsConfiguredOrigin("emby_dyn", unauthURL) {
		t.Fatal("Registry.IsConfiguredOrigin (loaded) returned wrong result")
	}

	// Open a fresh Registry where emby_dyn is NOT loaded yet; IsConfiguredOrigin must read disk.
	regCold, err := NewRegistry(RegistryOptions{
		PluginsDir:     pluginsDir,
		ProfileDir:     profileDir,
		DisableBuiltin: true,
	})
	if err != nil {
		t.Fatalf("NewRegistry(cold): %v", err)
	}
	defer regCold.Close()
	if regCold.Loaded("emby_dyn") != nil {
		t.Fatal("expected emby_dyn to be unloaded in cold registry")
	}
	if !regCold.IsConfiguredOrigin("emby_dyn", authURL) {
		t.Fatal("Registry.IsConfiguredOrigin (cold) failed to authorize persisted origin")
	}
	if regCold.IsConfiguredOrigin("emby_dyn", unauthURL) || regCold.IsConfiguredOrigin("emby_dyn", metaURL) {
		t.Fatal("Registry.IsConfiguredOrigin (cold) authorized unexpected origin")
	}
}

func TestSmartDirectRoutingLANAndTailscaleBypassProxy(t *testing.T) {
	t.Parallel()

	// Helper classification checks.
	for _, addr := range []string{
		"0.0.0.0", "::", "169.254.169.254", "169.254.1.2", "fe80::1",
		"224.0.0.1", "ff02::1", "fd00:ec2::254", "100.100.100.200", "255.255.255.255",
		"::ffff:169.254.169.254", "::ffff:100.100.100.200",
	} {
		if !IsMetadataOrBlockedAddr(netip.MustParseAddr(addr)) {
			t.Fatalf("IsMetadataOrBlockedAddr(%s) = false, want true", addr)
		}
	}
	if !IsMetadataOrBlockedAddr(netip.Addr{}) {
		t.Fatal("IsMetadataOrBlockedAddr(invalid) = false, want true")
	}
	for _, host := range []string{
		"localhost", "emby.localhost", "127.0.0.1", "::1",
		"nas.local", "10.0.0.5", "172.16.5.4", "192.168.1.5",
		"fd12:3456::1", "100.64.0.1", "100.127.255.254",
	} {
		if !IsLANOrTailscaleHost(host) {
			t.Fatalf("IsLANOrTailscaleHost(%q) = false, want true", host)
		}
	}
	for _, host := range []string{
		"emby.example.com", "1.1.1.1", "8.8.8.8",
		"169.254.169.254", "100.100.100.200", "fd00:ec2::254",
		"0.0.0.0", ".local", "",
	} {
		if IsLANOrTailscaleHost(host) {
			t.Fatalf("IsLANOrTailscaleHost(%q) = true, want false", host)
		}
	}

	// End-to-end proxy routing check: LAN/Tailscale bypass proxy; public DDNS uses proxy.
	var proxyHits atomic.Int32
	proxySrv, proxyURL := startForwardProxy(t, func() { proxyHits.Add(1) })
	_ = proxySrv

	var directHits atomic.Int32
	directSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		directHits.Add(1)
		_, _ = io.WriteString(w, "direct-lan")
	}))
	defer directSrv.Close()

	m := Manifest{
		ID: "emby_proxy_test",
		Network: NetworkPolicy{
			ProxyPolicy:            "proxy",
			AllowConfiguredOrigins: true,
		},
	}
	h, err := newPluginNetHost(m, RuntimeConfig{
		ProxyURL: proxyURL,
		Direct:   false,
	}, nil)
	if err != nil {
		t.Fatalf("newPluginNetHost: %v", err)
	}
	defer h.close()

	if err := h.origins.setCommitted([]string{
		directSrv.URL,
		"http://192.168.1.50:8096",
		"http://100.64.10.20:8096",
		"http://nas.local:8096",
		"http://emby.ddns.example:8096",
	}); err != nil {
		t.Fatalf("setCommitted: %v", err)
	}

	for _, lanURL := range []string{
		directSrv.URL + "/ping",
		"http://192.168.1.50:8096/ping",
		"http://100.64.10.20:8096/ping",
		"http://nas.local:8096/ping",
	} {
		req, _ := http.NewRequest(http.MethodGet, lanURL, nil)
		px, err := h.proxyFor(req)
		if err != nil || px != nil {
			t.Fatalf("proxyFor(%s) = (%v, %v), want (nil, nil)", lanURL, px, err)
		}
	}

	pubReq, _ := http.NewRequest(http.MethodGet, "http://emby.ddns.example:8096/System/Info", nil)
	px, err := h.proxyFor(pubReq)
	if err != nil || px == nil || px.String() != proxyURL {
		t.Fatalf("proxyFor(public) = (%v, %v), want %s", px, err, proxyURL)
	}

	// Live loopback request must hit directSrv without touching forward proxy.
	resp, err := h.client.Get(directSrv.URL + "/ping")
	if err != nil {
		t.Fatalf("direct LAN GET: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "direct-lan" || directHits.Load() != 1 || proxyHits.Load() != 0 {
		t.Fatalf("LAN request unexpected routing: body=%q directHits=%d proxyHits=%d", body, directHits.Load(), proxyHits.Load())
	}

	// Live public DDNS request must route through forward proxy.
	resp, err = h.client.Get("http://emby.ddns.example:8096/System/Info")
	if err != nil {
		t.Fatalf("public DDNS GET via proxy: %v", err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "via-proxy" || proxyHits.Load() != 1 {
		t.Fatalf("public DDNS unexpected routing: body=%q proxyHits=%d", body, proxyHits.Load())
	}
}

func TestMediaStreamMetadataProgressFieldsAndPlayProgressHook(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeDevPluginFiles(t, dir, `{
		"id": "emby_media_demo",
		"version": "1.0.0",
		"name": "EmbyMediaDemo",
		"label": "Emby 媒体测试",
		"entry": "plugin.ts",
		"capabilities": ["home", "detail", "interact", "play_progress"]
	}`, `
const watchedMap: Record<string, boolean> = {};

export function homeFeed(_cursor: string) {
	return {
		sections: [{
			id: "resume",
			title: "继续观看",
			cards: [{
				id: "item_1",
				title: "星际穿越",
				playable: true,
				progress_percent: 42.5,
				position_sec: 4250,
				duration_sec: 10000,
				watched: !!watchedMap["item_1"]
			}]
		}]
	};
}

export function episodes(_variantId: string) {
	return {
		episodes: [{
			id: "ep_1",
			number: 1,
			title: "第1集",
			token: "tok_ep_1",
			duration_sec: 3600,
			position_sec: 900,
			progress_percent: 25,
			watched: false
		}],
		offset: 0,
		limit: 50,
		total_count: 1,
		has_more: false
	};
}

export function resolvePlayable(episodeToken: string, _preferred: string) {
	return {
		stream_url: "http://192.168.1.5:8096/Videos/ep_1/stream.mkv?Static=true",
		url_kind: "direct",
		episode_id: "ep_1",
		episode_token: episodeToken,
		resume_position_sec: 900.5,
		duration_sec: 3600,
		play_session_id: "ps_001",
		media_source_id: "ms_001",
		subtitles: [{
			id: "sub_zh",
			label: "简体中文",
			lang: "chi",
			format: "vtt",
			url: "http://192.168.1.5:8096/Videos/ep_1/ms_001/Subtitles/3/Stream.vtt",
			headers: { "X-Emby-Token": "tok" },
			default: true,
			forced: false
		}],
		audio_tracks: [
			{ id: "aud_1", index: 1, label: "English 5.1", lang: "eng", codec: "eac3", channels: 6, stream_url: "http://192.168.1.5:8096/Videos/ep_1/main.m3u8?AudioStreamIndex=1", default: true },
			{ id: "aud_2", index: 2, label: "国语 2.0", lang: "chi", codec: "aac", channels: 2, stream_url: "http://192.168.1.5:8096/Videos/ep_1/main.m3u8?AudioStreamIndex=2" }
		],
		lines: [{
			id: "line_direct",
			provider_id: "emby",
			label: "原画直连 4K",
			url: "http://192.168.1.5:8096/Videos/ep_1/stream.mkv?Static=true",
			url_kind: "direct",
			media_source_id: "ms_001",
			play_session_id: "ps_001",
			subtitles: [{ id: "sub_zh", label: "简体中文", lang: "chi", format: "vtt", url: "http://192.168.1.5:8096/sub.vtt", default: true }],
			audio_tracks: [{ id: "aud_1", index: 1, label: "English 5.1", lang: "eng", codec: "eac3", channels: 6, default: true }]
		}]
	};
}

export function reportPlayProgress(ev: any) {
	const list = JSON.parse(host.kvGet("last_events") || "[]");
	list.push(ev);
	host.kvSet("last_events", JSON.stringify(list));
}

export function interact(workId: string, action: string, on: boolean) {
	if (action === "watched") {
		watchedMap[workId] = !!on;
	}
}

export function callAction(actionId: string) {
	if (actionId === "dump_events") {
		return { message: host.kvGet("last_events") || "[]" };
	}
	return { message: "" };
}
`)

	inst, err := LoadDir(dir, RuntimeConfig{})
	if err != nil {
		t.Fatalf("LoadDir: %v", err)
	}
	defer inst.Close()

	ctx := context.Background()

	// InteractWatched
	if err := inst.(Interactor).Interact(ctx, "item_1", InteractWatched, true); err != nil {
		t.Fatalf("Interact(watched): %v", err)
	}

	// CatalogCard progress fields
	hf, err := inst.HomeFeed(ctx, "")
	if err != nil {
		t.Fatalf("HomeFeed: %v", err)
	}
	card := hf.Sections[0].Cards[0]
	if card.ProgressPercent != 42.5 || card.PositionSec != 4250 || card.DurationSec != 10000 || !card.Watched {
		t.Fatalf("unexpected CatalogCard progress fields: %+v", card)
	}

	// EpisodeItem progress fields
	epPage, err := inst.Episodes(ctx, "item_1", 0, 50)
	if err != nil {
		t.Fatalf("Episodes: %v", err)
	}
	ep := epPage.Episodes[0]
	if ep.DurationSec != 3600 || ep.PositionSec != 900 || ep.ProgressPercent != 25 || ep.Watched {
		t.Fatalf("unexpected EpisodeItem progress fields: %+v", ep)
	}

	// ResolvedStream & LineOption subtitles, audio tracks, resume & session IDs
	stream, err := inst.ResolvePlayable(ctx, "tok_ep_1", "emby")
	if err != nil {
		t.Fatalf("ResolvePlayable: %v", err)
	}
	if stream.ResumePositionSec != 900.5 || stream.DurationSec != 3600 || stream.PlaySessionID != "ps_001" || stream.MediaSourceID != "ms_001" {
		t.Fatalf("unexpected ResolvedStream resume/session fields: %+v", stream)
	}
	if len(stream.Subtitles) != 1 || stream.Subtitles[0].Lang != "chi" || !stream.Subtitles[0].Default || stream.Subtitles[0].Headers["X-Emby-Token"] != "tok" {
		t.Fatalf("unexpected ResolvedStream.Subtitles: %+v", stream.Subtitles)
	}
	if len(stream.AudioTracks) != 2 || stream.AudioTracks[0].Codec != "eac3" || stream.AudioTracks[0].Channels != 6 || stream.AudioTracks[1].Index != 2 {
		t.Fatalf("unexpected ResolvedStream.AudioTracks: %+v", stream.AudioTracks)
	}
	if len(stream.Lines) != 1 || stream.Lines[0].MediaSourceID != "ms_001" || stream.Lines[0].PlaySessionID != "ps_001" ||
		len(stream.Lines[0].Subtitles) != 1 || len(stream.Lines[0].AudioTracks) != 1 {
		t.Fatalf("unexpected LineOption extensions: %+v", stream.Lines)
	}

	// PlayProgressReporter round-trip across start/progress/pause/stop.
	reporter, ok := inst.(PlayProgressReporter)
	if !ok {
		t.Fatal("scriptInstance must implement PlayProgressReporter")
	}
	sent := []PlayProgressEvent{
		{Event: PlayEventStart, WorkID: "item_1", EpisodeID: "ep_1", EpisodeToken: "tok_ep_1", PositionSec: 0, DurationSec: 3600, PlaySessionID: "ps_001", MediaSourceID: "ms_001"},
		{Event: PlayEventProgress, WorkID: "item_1", EpisodeID: "ep_1", EpisodeToken: "tok_ep_1", PositionSec: 120.5, DurationSec: 3600, PlaySessionID: "ps_001", MediaSourceID: "ms_001"},
		{Event: PlayEventPause, WorkID: "item_1", EpisodeID: "ep_1", EpisodeToken: "tok_ep_1", PositionSec: 125.0, DurationSec: 3600, Paused: true, PlaySessionID: "ps_001", MediaSourceID: "ms_001"},
		{Event: PlayEventStop, WorkID: "item_1", EpisodeID: "ep_1", EpisodeToken: "tok_ep_1", PositionSec: 3500, DurationSec: 3600, PlaySessionID: "ps_001", MediaSourceID: "ms_001"},
	}
	for _, ev := range sent {
		if err := reporter.ReportPlayProgress(ctx, ev); err != nil {
			t.Fatalf("ReportPlayProgress(%s): %v", ev.Event, err)
		}
	}

	// Note: inst uses an idle worker pool, so callAction reads persisted/shared KV cleanly.
	dumpRes, err := inst.(Configurable).CallAction(ctx, "dump_events", nil)
	if err != nil {
		t.Fatalf("dump_events: %v", err)
	}
	var gotEvents []PlayProgressEvent
	if err := json.Unmarshal([]byte(dumpRes.Message), &gotEvents); err != nil {
		t.Fatalf("unmarshal reported events: %v (%s)", err, dumpRes.Message)
	}
	if len(gotEvents) != len(sent) {
		t.Fatalf("reported %d events, want %d: %+v", len(gotEvents), len(sent), gotEvents)
	}
	for i := range sent {
		if gotEvents[i] != sent[i] {
			t.Fatalf("event[%d] = %+v, want %+v", i, gotEvents[i], sent[i])
		}
	}

	// Plugin without reportPlayProgress hook must return ErrUnsupported.
	plainDir := t.TempDir()
	writeDevPluginFiles(t, plainDir, `{"id":"no_prog","name":"NoProg","label":"NoProg","entry":"plugin.ts"}`, `export function homeFeed() { return { sections: [] }; }`)
	plainInst, err := LoadDir(plainDir, RuntimeConfig{})
	if err != nil {
		t.Fatalf("LoadDir(no_prog): %v", err)
	}
	defer plainInst.Close()
	if err := plainInst.(PlayProgressReporter).ReportPlayProgress(ctx, sent[0]); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("missing reportPlayProgress err = %v, want ErrUnsupported", err)
	}
}
