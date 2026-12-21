package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// Alt+← and Alt+→ go back and forward through the side buttons' history, for
// a mouse whose driver took those buttons (#1221); the keys can be bound anew.
func TestPageBackForwardKeys1221(t *testing.T) {
	t.Parallel()
	feed := stub("推荐", 2)
	a := withRoots(&app{pages: []*page{feed}, mouseSideNavigationConfigured: true}) // side buttons off
	tt := newTester(a)
	author := stub("@作者", 2)
	a.open(author)
	tt.Frame()

	tt.Key(ui.Alt, ui.KeyLeft)
	tt.Frame()
	if len(a.pages) != 1 {
		t.Fatalf("Alt+← left %d pages, want 1", len(a.pages))
	}
	tt.Key(ui.Alt, ui.KeyRight)
	tt.Frame()
	if len(a.pages) != 2 || a.cur() != author {
		t.Fatalf("Alt+→ shows %d pages, want @作者 back", len(a.pages))
	}

	a.bindKey(actNavBack, 0, keyCombo{ui.Alt, ui.KeyB})
	tt.Frame()
	tt.Key(ui.Alt, ui.KeyB)
	tt.Frame()
	if len(a.pages) != 1 {
		t.Fatalf("the key bound to 页面后退 left %d pages, want 1", len(a.pages))
	}
}
