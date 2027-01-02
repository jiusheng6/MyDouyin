package app

import (
	"testing"

	"douyin/internal/plugin"
)

func TestKanjuAccountSettings(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	env := newPluginTestEnv(t)
	a, tt := env.a, env.tt
	t.Cleanup(a.pluginsClose)
	bundle, ok := plugin.BuiltinBundle("kanju")
	if !ok {
		t.Fatal("missing kanju")
	}
	if _, err := a.ensurePluginRegistry().Install(bundle); err != nil {
		t.Fatal(err)
	}
	m, _ := plugin.ShippedManifest("kanju")
	internPluginManifest(m)
	p := a.ensurePlugin("kanju")
	a.mode, a.settingsOpen, a.settingsPage = p.mode(), true, settingsChannels
	tt.Frame()
	shotTo(t, tt, "1926-settings")
	if err := tt.Click("登录看剧AI"); err != nil {
		t.Fatalf("%v %q", err, tt.Texts())
	}
	tt.Frame()
	shotTo(t, tt, "1926-login")
	if !p.authOpen || !tt.HasText("导入凭证") || !tt.HasText("内置网页") {
		t.Fatalf("missing login choices %q", tt.Texts())
	}
}
