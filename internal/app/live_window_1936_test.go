package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	livepkg "douyin/internal/live"
)

// A live window's top row is as small as the category tag under it, which it
// leaves right below itself, and its controls stay clear of Windows' own (#1936).
func TestLiveWindow1936CompactTopRow(t *testing.T) {
	env := newMyLiveTestEnv(t)
	env.a.switchMode(modeLive)
	lw := env.a.liveOpenRoomInWindow(livepkg.PlatformSOOP, "669", "최가네 나츄x미키 단체합방", "최군형", "", "")
	env.settle()
	lw.cell.category = "토크/캠방"
	tt := ui.NewTester(lw.view, 480, 852)
	tt.SetScale(1.5)
	tt.SetTitleBar(ui.TitleBar{Height: liveWindowBarH, Right: 138, Bottom: liveWindowBarH})
	tt.Frame()
	tt.Move(240, 300)
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	shot(t, tt, "1936-window.png")
	tag, ok := tt.Find("토크/캠방")
	if !ok {
		t.Fatalf("no category: %q", tt.Texts())
	}
	title, _ := tt.Find(lw.cell.displayTitle())
	if title.H > tag.H+2 {
		t.Errorf("the title is %v tall, the category %v", title.H, tag.H)
	}
	for _, label := range []string{"收回主窗口", "置顶"} {
		if r, ok := tt.Find(label); !ok || r.H > 28 || r.X+r.W > 480-138 || r.Y+r.H > tag.Y {
			t.Errorf("%s at %+v over the category at %+v", label, r, tag)
		}
	}
	if tag.Y > 44 {
		t.Errorf("the category starts at %v, far under the row", tag.Y)
	}
}
