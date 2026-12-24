package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo"
)

func TestThemeLinuxGTKTitlebarButtonCSS(t *testing.T) {
	for _, want := range []string{
		"headerbar.mygo-window-controls button.titlebutton",
		"headerbar.mygo-window-controls button.titlebutton:hover",
		"headerbar.mygo-window-controls button.titlebutton:active",
		"background-size: 18px 18px;",
		"background-repeat: no-repeat;",
		"background-position: center;",
	} {
		if !strings.Contains(linuxGTKTitlebarButtonCSS, want) {
			t.Fatalf("linuxGTKTitlebarButtonCSS missing %q:\n%s", want, linuxGTKTitlebarButtonCSS)
		}
	}

	origSource := applyNativeThemeSource
	origCSS := applyNativeGTKCSS
	t.Cleanup(func() {
		applyNativeThemeSource = origSource
		applyNativeGTKCSS = origCSS
	})

	var gotSource mygo.ThemeSource
	var gotCSS []string
	applyNativeThemeSource = func(src mygo.ThemeSource) {
		gotSource = src
	}
	applyNativeGTKCSS = func(css string) error {
		gotCSS = append(gotCSS, css)
		return nil
	}

	a := &app{}
	a.orbit.theme = "dark"
	a.applyThemeSource()
	if len(gotCSS) != 0 {
		t.Fatalf("applyThemeSource with nil window should not call SetGTKCSS, got %d calls", len(gotCSS))
	}

	a.win = &mygo.Window{}
	a.applyThemeSource()
	if gotSource != mygo.ThemeDark {
		t.Fatalf("got theme source %v, want %v", gotSource, mygo.ThemeDark)
	}
	if len(gotCSS) != 1 || gotCSS[0] != linuxGTKTitlebarButtonCSS {
		t.Fatalf("expected applyThemeSource to install linuxGTKTitlebarButtonCSS, got %q", gotCSS)
	}
}
