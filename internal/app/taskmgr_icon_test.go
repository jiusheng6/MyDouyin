package app

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func iconTestPNG(t *testing.T, w, h int, c color.Color) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// rsrcSection lays res, by type and id, out as an executable's .rsrc section
// at rva.
func rsrcSection(rva uint32, res map[uint32]map[uint32][]byte) []byte {
	le := binary.LittleEndian
	var out []byte
	// dir appends a directory of n entries and gives where they start.
	dir := func(n int) int {
		out = le.AppendUint16(append(out, make([]byte, 14)...), uint16(n))
		out = append(out, make([]byte, 8*n)...)
		return len(out) - 8*n
	}
	types, i := dir(len(res)), 0
	for typ, ids := range res {
		le.PutUint32(out[types+8*i:], typ)
		le.PutUint32(out[types+8*i+4:], uint32(len(out))|1<<31)
		i++
		names, j := dir(len(ids)), 0
		for id, data := range ids {
			le.PutUint32(out[names+8*j:], id)
			le.PutUint32(out[names+8*j+4:], uint32(len(out))|1<<31)
			j++
			lang := dir(1)
			le.PutUint32(out[lang:], 0x0804)
			le.PutUint32(out[lang+4:], uint32(len(out)))
			out = le.AppendUint32(out, rva+uint32(len(out))+16)
			out = le.AppendUint32(out, uint32(len(data)))
			out = append(append(out, make([]byte, 8)...), data...)
		}
	}
	return out
}

// The resources written into the alias read back, as an .exe picked for its
// icon does, as the picture they were made of; each listed size is right.
func TestTaskMgrIconThroughPEResources(t *testing.T) {
	red := color.NRGBA{220, 30, 40, 255}
	group, images, err := peIconResources(iconTestPNG(t, 256, 256, red))
	if err != nil {
		t.Fatal(err)
	}
	icons := map[uint32][]byte{}
	for i, img := range images {
		icons[uint32(i+1)] = img
		e := group[6+14*i:]
		cfg, err := png.DecodeConfig(bytes.NewReader(img))
		if err != nil || byte(cfg.Width) != e[0] || int(binary.LittleEndian.Uint32(e[8:])) != len(img) || int(binary.LittleEndian.Uint16(e[12:])) != i+1 {
			t.Fatalf("entry %d = % x for a %d pixel image of %d bytes: %v", i, e[:14], cfg.Width, len(img), err)
		}
	}
	const rva = 0x5000
	rsrc := rsrcSection(rva, map[uint32]map[uint32][]byte{winRTIcon: icons, winRTGroupIcon: {101: group}})
	ico, err := peResources{rsrc, rva}.iconICO()
	if err != nil {
		t.Fatal(err)
	}
	img, format, err := image.Decode(bytes.NewReader(ico))
	if err != nil || format != "ico" || img.Bounds().Dx() != 256 {
		t.Fatalf("read back %s %v: %v", format, img, err)
	}
	if got := color.NRGBAModel.Convert(img.At(128, 128)); got != red {
		t.Fatalf("read back %v, want %v", got, red)
	}
	for n := range rsrc { // a damaged program is an error, not a crash
		_, _ = peResources{rsrc[:n], rva}.iconICO()
	}
}

// A wide picture keeps its shape, centered on a transparent square.
func TestTaskMgrIconImportsPicture(t *testing.T) {
	file := filepath.Join(t.TempDir(), "wide.png")
	if err := os.WriteFile(file, iconTestPNG(t, 400, 200, color.NRGBA{0, 90, 200, 255}), 0o644); err != nil {
		t.Fatal(err)
	}
	data, err := importTaskMgrIcon(file)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil || img.Bounds().Dx() != 256 || img.Bounds().Dy() != 256 {
		t.Fatalf("imported %v: %v", img, err)
	}
	if _, _, _, top := img.At(128, 10).RGBA(); top != 0 {
		t.Fatal("the space above is not transparent")
	}
	if _, _, _, mid := img.At(128, 128).RGBA(); mid != 0xffff {
		t.Fatal("the picture is not in the middle")
	}
}

// A picked icon shows on the windows and the tray at once, asks a restart for
// Task Manager, is there after it, and 恢复默认 takes it all back (#1598).
func TestTaskMgrIconLiveAndReset(t *testing.T) {
	origPrepare, origRelaunch := prepareTaskMgrAliasFn, relaunchApp
	t.Cleanup(func() { prepareTaskMgrAliasFn, relaunchApp = origPrepare, origRelaunch })
	var prepared []byte
	relaunched := 0
	prepareTaskMgrAliasFn = func(_ string, icon []byte) error { prepared = icon; return nil }
	relaunchApp = func(...string) { relaunched++ }

	factory, trays := fakeTrayFactory()
	pip := &fakeTitledPip{}
	file := filepath.Join(t.TempDir(), "settings.json")
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, newTray: factory, pipWins: []pipWindow{pip}})
	a.loadSettings(file)
	a.setAlwaysShowTray(true)
	icon := iconTestPNG(t, taskMgrIconSize, taskMgrIconSize, color.NRGBA{10, 160, 80, 255})

	if err := a.setTaskMgrIcon(icon); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(pip.icon, icon) || (*trays)[0].icon == nil || bytes.Equal((*trays)[0].icon, trayPNG) {
		t.Fatal("the icon is not on the window and the tray at once")
	}
	a.applyTaskMgrDisguise("", "")
	if relaunched != 1 || !bytes.Equal(prepared, icon) {
		t.Fatalf("应用并重启: %d restarts, the alias given %d bytes", relaunched, len(prepared))
	}

	next := withRoots(&app{pages: []*page{stub("推荐", 1)}, newTray: factory, pipWins: []pipWindow{pip}, taskMgrRunningIcon: taskMgrIconID(icon)})
	next.loadSettings(file)
	next.loadTaskMgrIcon()
	next.setAlwaysShowTray(true)
	if next.taskMgrNeedsRestart("") || !bytes.Equal(next.windowIcon(), icon) || bytes.Equal((*trays)[1].icon, trayPNG) {
		t.Fatal("the icon is not kept over the restart")
	}
	next.resetTaskMgrDisguise()
	if relaunched != 2 || !bytes.Equal(pip.icon, logoPNG) || !bytes.Equal((*trays)[1].icon, trayPNG) {
		t.Fatalf("恢复默认: %d restarts, or the user's icon still shows", relaunched)
	}
	if _, err := os.Stat(taskMgrIconFile(file)); !os.IsNotExist(err) {
		t.Fatalf("the icon's file is still there: %v", err)
	}
}

// An icon alone runs an alias under the app's own name, made anew as the icon
// changes and left for the original as it goes.
func TestTaskMgrAliasPlansForIcon(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "install")
	src, alias := filepath.Join(dir, "MyDouyin.exe"), filepath.Join(dir, "MyDouyin_host.exe")
	in := taskMgrAliasPlanInput{iconID: "one", curExe: src, sourceExe: src, sourceExists: true, sourceSize: 1, sourceMtime: 1, aliasDir: dir}
	if p := planTaskMgrAlias(in); p.action != aliasActionMaterializeAndLaunch || !sameAliasPath(p.targetExe, alias) {
		t.Fatalf("icon set: %+v", p)
	}
	in.curExe = alias
	in.meta = &taskMgrAliasMeta{SourceExe: src, SourceSize: 1, SourceMtime: 1, ExeName: "MyDouyin_host.exe", IconID: "one"}
	if p := planTaskMgrAlias(in); p.action != aliasActionRun || p.runningIcon != "one" {
		t.Fatalf("running with it: %+v", p)
	}
	in.iconID = "two"
	if p := planTaskMgrAlias(in); p.action != aliasActionMaterializeAndLaunch {
		t.Fatalf("icon changed: %+v", p)
	}
	in.iconID = ""
	if p := planTaskMgrAlias(in); p.action != aliasActionRelaunchOriginal {
		t.Fatalf("icon removed: %+v", p)
	}
}
