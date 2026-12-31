package app

import "testing"

// #1738: macOS puts a window that can go full screen there as it opens over
// the main window in full screen, and 小窗's StateKey then opens it so from
// then on.
func TestPipNeverFullScreen1738(t *testing.T) {
	t.Parallel()
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	if o := a.pipWindowOptions(); !o.DisableFullScreen {
		t.Fatalf("小窗 can go full screen: %+v", o)
	}
}
