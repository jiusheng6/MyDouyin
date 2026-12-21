package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// #1159: with the top tab strip on Windows and Linux, the window's own
// buttons, fixed at topBarHeight as the window opened, sit in the strip:
// it is as tall as they are, and its buttons share their center line. On
// macOS, without them, the strip keeps its height and its line.
func TestBrowserTopBarCentersOnWindowButtons(t *testing.T) {
	for _, tc := range []struct {
		name  string
		bar   ui.TitleBar
		wantH float32
		wantY float32 // the center line of the strip's buttons
	}{
		{"macOS", ui.TitleBar{}, browserTopBarHeight, 24},
		{"Windows", ui.TitleBar{Height: topBarHeight, Right: 138, Bottom: topBarHeight}, topBarHeight, topBarHeight / 2},
		{"Windows zoomed 125%", ui.TitleBar{Height: topBarHeight / 1.25, Right: 138 / 1.25, Bottom: topBarHeight / 1.25}, topBarHeight / 1.25, topBarHeight / 1.25 / 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newBrowserChromeTestApp()
			var insetH float32
			tt := ui.NewTester(func(c *ui.Context) {
				testViewMu.Lock()
				defer testViewMu.Unlock()
				a.view(c)
				_, insetH = a.browserChromeInset(c)
			}, 1100, 760)
			tt.Frame()
			if err := tt.Click("开启标签页模式"); err != nil {
				t.Fatal(err)
			}
			tt.SetTitleBar(tc.bar)
			tt.Frame()
			if insetH != tc.wantH {
				t.Fatalf("strip height = %v, want %v", insetH, tc.wantH)
			}
			for _, label := range []string{"全部标签页", "后退", "切换左侧竖向标签栏", "退出标签页模式"} {
				r, ok := tt.Find(label)
				if !ok {
					t.Fatalf("%s not shown", label)
				}
				if y := r.Y + r.H/2; y < tc.wantY-0.5 || y > tc.wantY+0.5 {
					t.Errorf("%s center = %v, want %v", label, y, tc.wantY)
				}
			}
			// The tabs hang from the strip's bottom edge.
			r, ok := tt.Find("新建标签页")
			want := tc.wantH - (tc.wantH-6)/2
			if y := r.Y + r.H/2; !ok || y < want-0.5 || y > want+0.5 {
				t.Errorf("tab row center = %v, want %v", y, want)
			}
		})
	}
}
