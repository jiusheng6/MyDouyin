package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
)

// #1110: signed out, 追剧 still offers its file backup, which is what a user
// without an account has to carry 追剧 to a phone.
func TestHGTrackOffersBackupSignedOut(t *testing.T) {
	store, _ := hg.NewHistoryStore("")
	_ = store.RecordProgress(hg.Series{ID: "s1", Title: "最近观看剧集"}, hg.Episode{ID: "e1", Index: 1}, time.Minute)
	h := &hgApp{hist: store, trackTab: 1, trackPicked: true}
	a := &app{hg: h}
	tt := ui.NewTester(func(c *ui.Context) { a.hgTrackView(c, h) }, 1100, 760)
	for _, label := range []string{"导出追剧", "导入追剧"} {
		if !tt.HasText(label) {
			t.Errorf("signed-out 追剧 has no %q", label)
		}
	}
	if tt.HasText("刷新") {
		t.Error("signed out, the cloud 刷新 showed")
	}
}
