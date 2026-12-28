package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// #1649: in 浏览器标签页模式, a key the user gave another action does that, saved
// before the tabs' keys could be changed or since, and a tab's key can be
// changed or cleared.
func TestBrowserTabNumbersYieldToCustomKeys1649(t *testing.T) {
	t.Parallel()
	a := newBrowserChromeTestApp()
	a.setBrowserMode(true)
	first := a.browser.tabs[0]
	a.openModeBrowserTab(modeBili, false)
	a.openModeBrowserTab(modeYouTube, false)
	tt := newTester(a)
	press := func(k keyCombo) {
		tt.Frame()
		tt.Key(k.mods, k.key)
		tt.Frame()
	}
	at := func(want *browserTab, what string) {
		t.Helper()
		if a.browser.activeID != want.id {
			t.Fatalf("%s: tab %d shows, want %d", what, a.browser.activeID, want.id)
		}
	}

	// 快速打开 B 站 has ⌘1 and 应用静音 ⌘[, as the settings saved them; ⌘9 is
	// still the tabs'.
	a.setKeyBindings(resolveKeys(map[string]string{
		keyActions[actQuickBili].id: formatCombos([]keyCombo{{ui.Cmd, ui.Key1}}),
		keyActions[actAppMute].id:   formatCombos([]keyCombo{{ui.Cmd, ui.KeyBracketLeft}}),
	}))
	press(keyCombo{ui.Cmd, ui.Key1})
	if a.mode != modeBili {
		t.Fatalf("⌘1 shows %v, want B 站, as the user set it", a.mode)
	}
	muted := a.globalMute
	press(keyCombo{ui.Cmd, ui.KeyBracketLeft})
	if a.globalMute == muted {
		t.Fatal("⌘[ did not mute, as the user set it")
	}
	a.activateBrowserTab(first.id)
	press(keyCombo{ui.Cmd, ui.Key9})
	at(a.browser.tabs[len(a.browser.tabs)-1], "⌘9")

	a.bindKey(actBrowserTab1, 0, keyCombo{ui.Alt, ui.KeyJ})
	press(keyCombo{ui.Alt, ui.KeyJ})
	at(first, "the first tab's new key")
	a.unbindKey(actBrowserTab9, 0)
	press(keyCombo{ui.Cmd, ui.Key9})
	at(first, "⌘9 cleared")
}
