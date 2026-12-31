package app

import (
	"fmt"
	"testing"

	"douyin/internal/dy"
	"douyin/internal/plugin"
	"github.com/egoist/mygo/ui"
)

// topBarClash is the first two controls of the top bar that cover each
// other, "" with none. The bar starts at x, y in the window.
func topBarClash(tt *ui.Tester, x, y float32) string {
	var top []ui.AccessInfo
	for _, ai := range tt.AccessAll() {
		if b := ai.Bounds; b.X >= x && b.Y >= y && b.Y+b.H <= y+topBarHeight && b.W > 0 && b.W < 700 {
			top = append(top, ai)
		}
	}
	within := func(o, in ui.Rect) bool {
		return o.X <= in.X && o.Y <= in.Y && o.X+o.W >= in.X+in.W && o.Y+o.H >= in.Y+in.H
	}
	for i, p := range top {
		for _, q := range top[i+1:] {
			a, b := p.Bounds, q.Bounds
			if a.X+0.01 < b.X+b.W && b.X+0.01 < a.X+a.W && // 0.01: side by side, rounded
				a.Y < b.Y+b.H && b.Y < a.Y+a.H && !within(a, b) && !within(b, a) {
				return fmt.Sprintf("%q %+v over %q %+v", p.Name, a, q.Name, b)
			}
		}
	}
	return ""
}

// The search field keeps between the way back and the buttons at the right
// with the tabs down the window's side too, which moves the whole bar over
// (#1879), in each mode with a field there.
func TestTopBarSearchClearOfButtons1879(t *testing.T) {
	defer uiEnglish.Store(uiEnglish.Load())
	// The room Windows' buttons leave: the brand starts at 20 there, not at
	// brandBarLeft, whatever this runs on.
	bar := ui.TitleBar{Height: topBarHeight, Right: 138 - (brandBarLeft() - brandBarLeftFor("windows")), Bottom: topBarHeight}
	xhs := plugin.Manifest{ID: "xhs1879", Name: "MyXHS", Label: "小红书", Layout: plugin.LayoutWaterfall, Capabilities: []string{plugin.CapCatalog, plugin.CapSearch},
		Channels: []plugin.ChannelSpec{{ID: "explore", Title: "发现", Kind: "grid"}}}
	for _, en := range []bool{false, true} {
		uiEnglish.Store(en)
		for _, tabs := range []string{"off", "top", "side"} {
			for _, mode := range []appMode{modeDouyin, modeTikTok, modeBili, modeYouTube, modeHongguo, modeRenren, modeTVBox, modeFanqie, modeXimalaya, modeLive, pluginMode(xhs.ID)} {
				for _, w := range []int{minWinW, 1220, 1626} {
					name := fmt.Sprintf("en=%v/tabs=%s/%v/%d", en, tabs, mode, w)
					t.Run(name, func(t *testing.T) {
						a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
						stubOfflineServices(a)
						if mode.isPlugin() {
							env, _, _ := newPreviewTestPluginEnv(t, xhs.ID, xhs, &fakePreviewPlugin{})
							a = env.a
						}
						a.signedIn, a.me = true, dy.User{Name: "phoh"}
						if mode == modeDouyin {
							a.pages = append(a.pages, &page{title: "搜索：糖醋里脊本脊", query: "糖醋里脊本脊", done: true, grid: true})
							a.query = "糖醋里脊本脊"
						} else {
							a.switchMode(mode)
						}
						if tabs != "off" {
							a.setBrowserMode(true)
						}
						var x, y float32
						if tabs == "side" {
							a.setBrowserTabLayout(browserTabsSide)
							x = browserSideBarWidth
						}
						tt := newTesterSized(a, w, 800)
						tt.SetTitleBar(bar)
						for range 4 {
							tt.Frame()
						}
						if tabs == "top" {
							y = topBarHeight
						}
						shotTo(t, tt, fmt.Sprintf("%v-en%v-%s-%d", mode, en, tabs, w))
						if mode == modeDouyin {
							field, ok := tt.Access(tl("搜索"))
							if !ok || field.Bounds.W < 60 {
								t.Errorf("search field %+v", field.Bounds)
							}
						}
						if clash := topBarClash(tt, x, y); clash != "" {
							t.Error(clash)
						}
						if mode == modeDouyin {
							a.pages, a.query = a.pages[:1], ""
							for range 4 {
								tt.Frame()
							}
							shotTo(t, tt, fmt.Sprintf("%v-root-en%v-%s-%d", mode, en, tabs, w))
							if clash := topBarClash(tt, x, y); clash != "" {
								t.Error("推荐: " + clash)
							}
						}
					})
				}
			}
		}
	}
}
