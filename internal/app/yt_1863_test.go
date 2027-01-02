package app

import (
	"path/filepath"
	"testing"

	"douyin/internal/yt"
)

// The content language and region picked in the settings reach the client at
// once and are kept for the next launch (#1863).
func TestYTContentLocaleSettings(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 16), settingsFile: file, volume: 1,
		newYTService: func(yt.Config) yt.Service { return &stubYTService{} }})
	a.loadSettings(file)
	tt := newTester(a)
	t.Cleanup(a.ytClose)
	locale := a.ytConfig().Locale
	a.openModeSettings(modeYouTube)
	for _, pick := range [][2]string{{"YouTube 内容语言", "日本語"}, {"YouTube 内容地区", "日本"}} {
		a.settingsQuery = pick[0]
		tt.Frame()
		if err := tt.Click("自动"); err != nil {
			t.Fatalf("%v, texts %q", err, tt.Texts())
		}
		tt.Frame()
		if err := tt.Click(pick[1]); err != nil {
			t.Fatalf("%v, texts %q", err, tt.Texts())
		}
		tt.Frame()
		shot(t, tt, "1863-"+pick[1]+".png")
	}
	if l, r := locale(); l != "ja" || r != "JP" {
		t.Fatalf("the client is told %q %q", l, r)
	}
	flushTestSettings(t, a)
	b := &app{}
	b.loadSettings(file)
	if l, r := b.ytConfig().Locale(); l != "ja" || r != "JP" {
		t.Fatalf("the next launch has %q %q", l, r)
	}
}
