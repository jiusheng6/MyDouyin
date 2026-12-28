package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// shotTo keeps the tester's picture when MYDOUYIN_SHOTS names a folder.
func shotTo(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("MYDOUYIN_SHOTS")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

// 应用图标 puts a mode's icon on the windows and the tray at once, says which is
// in use after a restart too, and 抖音 goes back to the app's own (#1650).
func TestAppIconPresets(t *testing.T) {
	factory, trays := fakeTrayFactory()
	pip := &fakeTitledPip{}
	file := filepath.Join(t.TempDir(), "settings.json")
	open := func() (*app, *ui.Tester) {
		a := withRoots(&app{pages: []*page{stub("推荐", 1)}, newTray: factory, pipWins: []pipWindow{pip}})
		a.loadSettings(file)
		a.loadTaskMgrIcon()
		a.setAlwaysShowTray(true)
		tt := newTester(a)
		tt.Frame()
		for _, label := range []string{"设置", "外观与窗口"} {
			if err := tt.Click(label); err != nil {
				t.Fatalf("click %s: %v", label, err)
			}
			tt.Frame()
		}
		return a, tt
	}
	a, tt := open()
	clickScrolled(t, tt, "人人视频图标")
	tt.Frame()
	shotTo(t, tt, "app-icon")
	if a.taskMgrIcon == nil || string(pip.icon) != string(a.taskMgrIcon.png) || string((*trays)[0].icon) != string(a.taskMgrIcon.tray) {
		t.Fatal("the picked icon is not on the window and the tray")
	}

	a, tt = open()
	if a.taskMgrIcon == nil || appIcons[a.taskMgrIcon.preset].name != "人人视频" {
		t.Fatalf("after a restart the icon is %+v", a.taskMgrIcon)
	}
	clickScrolled(t, tt, "抖音图标")
	if _, err := os.Stat(taskMgrIconFile(file)); a.taskMgrIcon != nil || !os.IsNotExist(err) {
		t.Fatalf("抖音 left the icon: %v", err)
	}
}
