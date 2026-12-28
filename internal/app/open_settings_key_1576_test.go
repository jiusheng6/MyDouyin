package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// ⌘, (Ctrl+, off macOS) opens 设置 as its button does. Pressed again it leaves
// 设置 on the page it shows.
func TestOpenSettingsKey1576(t *testing.T) {
	t.Parallel()
	a := withRoots(&app{pages: []*page{stub("推荐", 2)}})
	tt := newTester(a)
	tt.Frame()

	tt.Key(0, ui.KeyComma)
	tt.Frame()
	if a.settingsOpen {
		t.Fatal("a comma alone opened 设置")
	}
	tt.Key(ui.Cmd, ui.KeyComma)
	tt.Frame()
	if _, ok := tt.Access("关闭设置"); !ok {
		t.Fatal("设置 does not show after its key")
	}

	a.settingsPage = settingsLook
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyComma)
	tt.Frame()
	if !a.settingsOpen || a.settingsPage != settingsLook {
		t.Fatalf("the key pressed again: open %v, page %v; want 设置 left as it was", a.settingsOpen, a.settingsPage)
	}
}

// In a text field the key still opens 设置, but bound to a letter it types.
func TestOpenSettingsKeyInTextField1576(t *testing.T) {
	t.Parallel()
	focused := func(t *testing.T) (*app, *ui.Tester) {
		a := withRoots(&app{pages: []*page{stub("推荐", 2)}})
		tt := newTester(a)
		tt.Frame()
		tt.Key(ui.Cmd, ui.KeyF)
		tt.Frame()
		tt.Type("a,")
		tt.Frame()
		if a.query != "a," || a.settingsOpen {
			t.Fatalf("typing in the search box: query %q, 设置 open %v", a.query, a.settingsOpen)
		}
		return a, tt
	}

	a, tt := focused(t)
	tt.Key(ui.Cmd, ui.KeyComma)
	tt.Frame()
	if !a.settingsOpen || a.query != "a," {
		t.Fatalf("⌘, in the search box: 设置 open %v, query %q", a.settingsOpen, a.query)
	}

	a, tt = focused(t)
	a.bindKey(actOpenSettings, 0, keyCombo{0, ui.KeyU})
	tt.Frame()
	tt.Key(0, ui.KeyU)
	tt.Frame()
	if a.settingsOpen {
		t.Fatal("a letter bound to 打开设置 opened it from the search box")
	}
}

func TestOpenSettingsKeyWaitsBehindDialog1576(t *testing.T) {
	t.Parallel()
	a := withRoots(&app{pages: []*page{stub("推荐", 2)}})
	a.hubUI.open = true
	tt := newTester(a)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyComma)
	tt.Frame()
	if a.settingsOpen {
		t.Fatal("设置 opened over another dialog")
	}
}

// A user who had given ⌘, to another action keeps it there.
func TestOpenSettingsKeyLeavesCustomBinding1576(t *testing.T) {
	t.Parallel()
	comma := keyCombo{ui.Cmd, ui.KeyComma}
	b := resolveKeys(map[string]string{"clear": comma.String()})
	if len(b[actOpenSettings].combos) != 0 || len(b[actClear].combos) != 1 {
		t.Fatalf("打开设置 %v, 清屏 %v; want ⌘, left to 清屏", b[actOpenSettings].combos, b[actClear].combos)
	}
	d := resolveKeys(nil)
	if owners := keyOwners(&d, actOpenSettings, actNone, comma); len(owners) != 0 {
		t.Fatalf("⌘, is also the default of %v", owners)
	}
}
