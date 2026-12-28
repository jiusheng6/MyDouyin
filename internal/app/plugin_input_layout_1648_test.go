package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// #1648: 插件快捷键与滚轮 says what it is for once, across the card, and each
// plugin's three choices show whole under its name, in a narrow window too.
func TestPluginInputSettingsFit1648(t *testing.T) {
	t.Parallel()
	env := newPluginTestEnv(t)
	registerFakeTimelineTwitter(t, env.a, &fakeTimelinePlugin{})
	env.a.openSettings(settingsKeys)
	env.a.settingsKeyQuery = "插件快捷键与滚轮"
	name := pluginDisplayLabel(env.a.pluginManifests()[0])
	for _, w := range []int{1280, 640, 420} {
		env.tt.SetSize(w, 900)
		env.tt.Frame()
		choices := []string{"插件 ↑/↓ 键行为选择", "插件画面滚轮行为选择", "插件画面适配选择"}
		at := map[string]ui.Rect{} // of what shows, the clipped part left out
		for range 40 {
			for _, s := range append(choices, name) {
				at[s], _ = env.tt.Find(s)
			}
			if at[choices[2]].H > 20 {
				break
			}
			env.tt.Scroll(float32(w)*0.7, 500, 0, 40)
			env.tt.Frame()
		}
		title := at[name]
		for _, s := range choices {
			if r := at[s]; r.W < 100 || r.H < 20 || r.X < title.X || r.X+r.W > title.X+title.W+1 || r.Y < title.Y+title.H {
				t.Errorf("at %d: %s at %+v, not whole under %s %+v", w, s, r, name, title)
			}
		}
		n := 0
		for _, s := range env.tt.Texts() {
			if s == "为已安装的插件单独设置播放时的 ↑/↓ 方向键与画面滚轮行为，默认跟随插件与全局设置" {
				n++
			}
		}
		if n != 1 || !env.tt.HasText(pluginTimelineWheelNote) {
			t.Errorf("at %d: the note shows %d times, the timeline's %v", w, n, env.tt.HasText(pluginTimelineWheelNote))
		}
	}
}
