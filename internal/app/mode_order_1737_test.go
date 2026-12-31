package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// groupsText1737 is what the brand menu and the edge dock list, top to bottom.
func groupsText1737(a *app) string {
	var out []string
	for _, g := range a.visibleModeGroups() {
		ids := make([]string, len(g.modes))
		for i, m := range g.modes {
			ids[i] = m.String()
		}
		out = append(out, strings.TrimPrefix(g.name+":", ":")+strings.Join(ids, "+"))
	}
	return strings.Join(out, " ")
}

// An order saved before #1737 lists the same as it did, 聚合直播 over 阅读听书 and
// 插件 where its first plugin is.
func TestModeOrderFromBefore1737(t *testing.T) {
	t.Parallel()
	for order, want := range map[string]string{
		`[]`: "短视频:douyin+tiktok 红果:hongguo 视频社区:bilibili+youtube 影视剧集:renren+tvbox 聚合直播:live 阅读听书:fanqie+ximalaya 插件:dongpian+weread",
		`["weread","douyin","hongguo","tiktok","bilibili","youtube","renren","tvbox","fanqie","live","ximalaya","dongpian"]`: "插件:weread+dongpian 短视频:douyin+tiktok 红果:hongguo 视频社区:bilibili+youtube 影视剧集:renren+tvbox 阅读听书:fanqie+ximalaya 聚合直播:live",
		`["hongguo","douyin","tiktok","bilibili","youtube","renren","tvbox","fanqie","live","ximalaya","dongpian","weread"]`: "红果:hongguo 短视频:douyin+tiktok 视频社区:bilibili+youtube 影视剧集:renren+tvbox 聚合直播:live 阅读听书:fanqie+ximalaya 插件:dongpian+weread",
	} {
		if got := groupsText1737(settingsApp(t, `{"modeOrder":`+order+`}`)); got != want {
			t.Errorf("%s lists\n%s, want\n%s", order, got, want)
		}
	}
}

// In 频道顺序与显示 a plugin goes up past the built-in modes by itself, one step
// a click, and the others stay in 插件; a group of the user's own takes modes
// and plugins alike. The menu, the ⌘ keys and a restart follow (#1737).
func TestPluginsAmongModes1737(t *testing.T) {
	a := settingsApp(t, `{}`)
	registerFakeNovaPlugin(a)
	weread, nova := pluginMode("weread"), pluginMode("novavod")
	tt := newTester(a)
	a.openSettings(settingsChannels)
	tt.Frame()
	lists := func(want string) {
		t.Helper()
		tt.Frame()
		if got := groupsText1737(a); got != want {
			t.Fatalf("lists\n%s, want\n%s", got, want)
		}
	}
	click := func(label string) {
		t.Helper()
		tt.Frame()
		tt.Scroll(700, 500, 0, -9000)
		tt.Advance(time.Second)
		tt.Frame()
		tvClickScrolled(t, a, tt, label)
		tt.Frame()
	}
	choose := func(m appMode, option string) {
		t.Helper()
		click(a.modeTitle(m) + " 的分组")
		if err := tt.Click(option); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	const builtin = "短视频:douyin+tiktok 红果:hongguo 视频社区:bilibili+youtube 影视剧集:renren+tvbox "

	title := a.modeTitle(weread)
	click(title + " 上移") // in 插件, past 懂片帝
	lists(builtin + "聚合直播:live 阅读听书:fanqie+ximalaya 插件:weread+dongpian+novavod")
	click(title + " 移出分组，排到前面")
	lists(builtin + "聚合直播:live 阅读听书:fanqie+ximalaya weread 插件:dongpian+novavod")
	click(title + " 上移")
	lists(builtin + "聚合直播:live weread 阅读听书:fanqie+ximalaya 插件:dongpian+novavod")
	click(title + " 上移")
	lists(builtin + "weread 聚合直播:live 阅读听书:fanqie+ximalaya 插件:dongpian+novavod")
	if key := a.modeKeyName(weread); !strings.HasSuffix(key, "5") {
		t.Fatalf("%s has %q, want ⌘5", title, key)
	}
	choose(nova, modeAloneLabel)
	lists(builtin + "weread 聚合直播:live 阅读听书:fanqie+ximalaya 插件:dongpian novavod")

	choose(modeYouTube, modeNewGroupLabel)
	tt.Type("常看")
	if err := tt.Click("确定"); err != nil {
		t.Fatal(err)
	}
	choose(weread, "常看")
	lists("短视频:douyin+tiktok 红果:hongguo 视频社区:bilibili 常看:youtube+weread 影视剧集:renren+tvbox 聚合直播:live 阅读听书:fanqie+ximalaya 插件:dongpian novavod")
	for range 3 {
		click("分组「常看」上移")
	}
	click("重命名分组「常看」")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("每天")
	tt.Key(0, ui.KeyEnter)
	const mixed = "每天:youtube+weread 短视频:douyin+tiktok 红果:hongguo 视频社区:bilibili 影视剧集:renren+tvbox 聚合直播:live 阅读听书:fanqie+ximalaya 插件:dongpian novavod"
	lists(mixed)
	tt.Scroll(700, 500, 0, -9000)
	tt.Advance(time.Second)
	tt.Frame()
	shotTo(t, tt, "order-settings")

	data, err := a.settingsBackupJSON(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	again := settingsApp(t, `{}`)
	registerFakeNovaPlugin(again)
	if _, err := again.restoreSettings(data); err != nil || groupsText1737(again) != mixed {
		t.Fatalf("restored %q: %v", groupsText1737(again), err)
	}

	a.settingsOpen = false
	tt.Frame()
	tt.Key(ui.Cmd, ui.Key1)
	tt.Frame()
	if a.mode != modeYouTube {
		t.Fatalf("⌘1 opened %v, want the first of 每天", a.mode)
	}
	a.switchMode(modeDouyin)
	a.brandMenuOpen = true
	tt.Frame()
	tt.Frame()
	shotTo(t, tt, "order-menu")
	yt, okYT := tt.Find("切换到 " + a.modeTitle(modeYouTube))
	wr, okWR := tt.Find("切换到 " + title)
	dy, okDY := tt.Find("切换到 " + a.modeTitle(modeDouyin))
	if !tt.HasText("每天") || !okYT || !okWR || !okDY || yt.Y != wr.Y || yt.Y >= dy.Y {
		t.Fatalf("menu: YouTube %v, %s %v, 抖音 %v in %q", yt, title, wr, dy, tt.Texts())
	}
	tt.SetSize(1100, 560)
	tt.Frame()
	tt.Frame()
	shotTo(t, tt, "order-menu-low")
	if quit, ok := tt.Find("退出海雀"); !ok || quit.Y+quit.H > 560 {
		t.Fatalf("in a low window 退出 is at %v", quit)
	}
	tt.SetSize(1100, 760)
	a.brandMenuOpen = false
	tt.Move(2, 400)
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	shotTo(t, tt, "order-dock")
	if !a.edge.open || !tt.HasText("每天") {
		t.Fatalf("the edge dock lists %q", tt.Texts())
	}

	a.openSettings(settingsChannels)
	click("恢复默认") // the row's name, scrolled to; its button is at the right end
	tt.Scroll(700, 500, 0, 160)
	tt.Advance(time.Second)
	tt.Frame()
	reset, _ := tt.Find("恢复默认")
	tt.ClickAt(885, reset.Y+30)
	tt.Frame()
	if s := a.current(); s.ModeOrder != nil || s.ModeGroups != nil {
		t.Fatalf("恢复默认 left %q %q", s.ModeOrder, s.ModeGroups)
	}
}

// 聚合直播 stays where it is put next to 阅读听书, whichever comes first.
func TestLiveAndReadTradePlaces1737(t *testing.T) {
	t.Parallel()
	a := settingsApp(t, `{}`)
	at := func(key string) int {
		return slices.IndexFunc(a.modes.entries(), func(g modeGroup) bool { return g.key == key })
	}
	a.modes.moveGroup("hongguo", 1)
	for range 5 {
		a.modes.moveGroup("hongguo", 1)
	}
	for range 3 {
		before := at("read") < at("live")
		a.modes.moveGroup("read", onOff(before, 1, -1))
		if after := at("read") < at("live"); after == before {
			t.Fatalf("they did not trade places: %v", a.modes.ordered())
		}
	}
}
