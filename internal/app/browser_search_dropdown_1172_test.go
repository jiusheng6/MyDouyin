package app

import (
	"math"
	"testing"

	"douyin/internal/dy"
	"github.com/egoist/mygo/ui"
)

func TestBrowserSearchDropdownFollowsSearchField(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		bar  ui.TitleBar
		side bool
	}{
		{name: "classic", bar: ui.TitleBar{}},
		{name: "macOS top tabs", bar: ui.TitleBar{}},
		{name: "Windows 56px top tabs", bar: ui.TitleBar{Height: topBarHeight, Right: 138, Bottom: topBarHeight}},
		{name: "side tabs", bar: ui.TitleBar{}, side: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := withRoots(&app{
				mode:  modeDouyin,
				pages: []*page{stub("推荐", 1)},
				hot:   []dy.Hot{{Word: "热搜词"}},
				query: "",
			})
			if tc.name != "classic" {
				a.setBrowserMode(true)
				if tc.side {
					a.setBrowserTabLayout(browserTabsSide)
				}
			}
			var field ui.Rect
			focusSearch := false
			tt := ui.NewTester(func(c *ui.Context) {
				testViewMu.Lock()
				defer testViewMu.Unlock()
				a.view(c)
				field = c.Resolve(a.searchBox).Bounds()
				if focusSearch {
					c.Resolve(a.searchBox).Focus()
				}
			}, 1100, 760)
			tt.SetTitleBar(tc.bar)
			tt.Frame()
			if field.W == 0 {
				t.Fatal("search field not rendered")
			}
			focusSearch = true
			tt.Frame()
			tt.Frame()

			hot, ok := tt.Find("抖音热搜")
			if !ok {
				t.Fatalf("search dropdown not rendered: %q", tt.Texts())
			}
			if hot.Y < field.Y+field.H {
				t.Fatalf("dropdown title starts at %.1f above search bottom %.1f, field=%+v hot=%+v", hot.Y, field.Y+field.H, field, hot)
			}
			if math.Abs(float64(hot.X-field.X)) > 8 {
				t.Fatalf("dropdown is not horizontally aligned with search field, field=%+v hot=%+v", field, hot)
			}
		})
	}
}
