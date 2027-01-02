package app

import (
	"bytes"
	"crypto/sha256"
	"debug/pe"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"golang.org/x/image/draw"

	"douyin/internal/atomicfile"
	"douyin/internal/titledrag"
)

// taskMgrIcon is the user's own icon for the windows, the tray and, through
// the alias executable, Task Manager (#1598).
type taskMgrIcon struct {
	png    []byte // taskMgrIconSize square, as kept on disk
	tray   []byte // the same at the tray's 32 pixels
	bitmap *ui.Bitmap
	preset int // the appIconPresets entry it is, 0 for a picture of the user's own
}

const (
	taskMgrIconSize = 256

	winRTIcon      = 3 // resource types
	winRTGroupIcon = 14
)

// peIconSizes are the sizes mygo build gives the executable's own icon, so
// a custom one replaces each of its images.
var peIconSizes = []int{16, 24, 32, 48, 64, 128, 256}

var errNoPEIcon = errors.New("这个程序里没有图标")

func newTaskMgrIcon(data []byte) (*taskMgrIcon, error) {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	tray, err := iconPNG(img, 32)
	if err != nil {
		return nil, err
	}
	bitmap, err := ui.DecodeBitmap(data)
	return &taskMgrIcon{png: data, tray: tray, bitmap: bitmap, preset: appIconPresetOf(img)}, err
}

// taskMgrIconFile is where the icon is kept, beside the settings: a file of
// its own, so no backup carries it to another computer.
func taskMgrIconFile(settingsFile string) string {
	return filepath.Join(filepath.Dir(settingsFile), "taskmgr-icon.png")
}

// taskMgrIconID tells icons apart, "" for the app's own.
func taskMgrIconID(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8])
}

// iconPNG fits img into a transparent square of size pixels.
func iconPNG(img image.Image, size int) ([]byte, error) {
	var buf bytes.Buffer
	err := png.Encode(&buf, squareIcon(img, size))
	return buf.Bytes(), err
}

func squareIcon(img image.Image, size int) *image.NRGBA {
	b := img.Bounds()
	long := max(b.Dx(), b.Dy())
	w, h := max(1, b.Dx()*size/long), max(1, b.Dy()*size/long)
	x, y := (size-w)/2, (size-h)/2
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	draw.CatmullRom.Scale(dst, image.Rect(x, y, x+w, y+h), img, b, draw.Src, nil)
	return dst
}

// importTaskMgrIcon reads the icon of a picture, an .ico or a program.
func importTaskMgrIcon(path string) ([]byte, error) {
	var data []byte
	var err error
	if strings.EqualFold(filepath.Ext(path), ".exe") {
		if data, err = peIconICO(path); err != nil {
			// Windows keeps the icons of its own programs apart from them.
			mun := filepath.Join(os.Getenv("SystemRoot"), "SystemResources", filepath.Base(path)+".mun")
			if ico, merr := peIconICO(mun); merr == nil {
				data, err = ico, nil
			}
		}
	} else {
		data, err = os.ReadFile(path)
	}
	if err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return iconPNG(img, taskMgrIconSize)
}

// peIconResources makes data the RT_ICON resources, numbered from 1, and the
// RT_GROUP_ICON listing them.
func peIconResources(data []byte) (group []byte, images [][]byte, err error) {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, nil, err
	}
	le := binary.LittleEndian
	group = le.AppendUint16(le.AppendUint16(make([]byte, 2), 1), uint16(len(peIconSizes)))
	for i, size := range peIconSizes {
		p, err := iconPNG(img, size)
		if err != nil {
			return nil, nil, err
		}
		images = append(images, p)
		group = append(group, byte(size), byte(size), 0, 0) // 256 is written 0
		group = le.AppendUint16(le.AppendUint16(group, 1), 32)
		group = le.AppendUint32(group, uint32(len(p)))
		group = le.AppendUint16(group, uint16(i+1))
	}
	return group, images, nil
}

// peResources is an executable's .rsrc section, directories of type, then
// name, then language.
type peResources struct {
	data []byte
	rva  uint32
}

// child is the offset of the directory at dir's entry id, or of its first
// entry when id is 0.
func (r peResources) child(dir, id uint32) (uint32, bool) {
	le := binary.LittleEndian
	if uint64(dir)+16 > uint64(len(r.data)) {
		return 0, false
	}
	entries := r.data[dir+16:]
	for range int(le.Uint16(r.data[dir+12:])) + int(le.Uint16(r.data[dir+14:])) {
		if len(entries) < 8 {
			break
		}
		if id == 0 || le.Uint32(entries) == id {
			return le.Uint32(entries[4:]) &^ (1 << 31), true
		}
		entries = entries[8:]
	}
	return 0, false
}

// find is the first language of resource id of typ, or typ's first resource
// when id is 0.
func (r peResources) find(typ, id uint32) []byte {
	names, ok := r.child(0, typ)
	langs, ok2 := r.child(names, id)
	entry, ok3 := r.child(langs, 0)
	if !ok || !ok2 || !ok3 || uint64(entry)+8 > uint64(len(r.data)) {
		return nil
	}
	at := uint64(binary.LittleEndian.Uint32(r.data[entry:]) - r.rva)
	end := at + uint64(binary.LittleEndian.Uint32(r.data[entry+4:]))
	if end > uint64(len(r.data)) {
		return nil
	}
	return r.data[at:end]
}

// peIconICO is the icon Explorer shows for the executable at path, its first,
// as an .ico file.
func peIconICO(path string) ([]byte, error) {
	f, err := pe.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sec := f.Section(".rsrc")
	if sec == nil {
		return nil, errNoPEIcon
	}
	data, err := sec.Data()
	if err != nil {
		return nil, err
	}
	return peResources{data, sec.VirtualAddress}.iconICO()
}

func (r peResources) iconICO() ([]byte, error) {
	const header, groupEntry, icoEntry = 6, 14, 16
	group := r.find(winRTGroupIcon, 0)
	if len(group) < header+groupEntry {
		return nil, errNoPEIcon
	}
	n := min(int(binary.LittleEndian.Uint16(group[4:])), (len(group)-header)/groupEntry)
	ico := binary.LittleEndian.AppendUint16(bytes.Clone(group[:4]), uint16(n))
	var images []byte
	for i := range n {
		e := group[header+i*groupEntry:]
		img := r.find(winRTIcon, uint32(binary.LittleEndian.Uint16(e[12:])))
		ico = append(ico, e[:8]...)
		ico = binary.LittleEndian.AppendUint32(ico, uint32(len(img)))
		ico = binary.LittleEndian.AppendUint32(ico, uint32(header+n*icoEntry+len(images)))
		images = append(images, img...)
	}
	return append(ico, images...), nil
}

// windowIcon is what the windows show: the user's icon, or nil for the
// executable's. After 恢复默认 that is still the user's until a restart, so
// the app's own is given then.
func (a *app) windowIcon() []byte {
	h := a.hostApp()
	switch {
	case h.taskMgrIcon != nil:
		return h.taskMgrIcon.png
	case h.taskMgrRunningIcon != "":
		return logoPNG
	}
	return nil
}

// newWindow opens a window with the user's icon.
func (a *app) newWindow(opts mygo.WindowOptions) *mygo.Window {
	w := mygo.NewWindow(opts)
	if runtime.GOOS == "windows" && !titledrag.Install(w.NativeHandle()) {
		log.Print("douyin: a click on the title bar will hold up the videos")
	}
	if icon := a.windowIcon(); icon != nil {
		if err := w.SetIcon(icon); err != nil {
			log.Printf("douyin: window icon: %v", err)
		}
	}
	return w
}

// trayIcon is the tray's icon, dotted while there are unread DMs.
func (a *app) trayIcon(unread bool) []byte {
	icon := trayPNG
	if own := a.hostApp().taskMgrIcon; own != nil {
		icon = own.tray
	}
	if unread {
		return unreadTrayPNG(icon)
	}
	return icon
}

// loadTaskMgrIcon takes up the icon saved beside the settings.
func (a *app) loadTaskMgrIcon() {
	data, err := os.ReadFile(taskMgrIconFile(a.settingsFile))
	if err != nil {
		return
	}
	if icon, err := newTaskMgrIcon(data); err == nil {
		a.taskMgrIcon = icon
	}
}

func (a *app) pickTaskMgrIcon() {
	opts := mygo.OpenDialogOptions{Parent: a.win, Title: tl("选择图标"), Filters: []mygo.FileFilter{{
		Name: tl("图片或程序"), Extensions: []string{"ico", "png", "jpg", "jpeg", "webp", "gif", "exe"},
	}}}
	go func() {
		paths, err := mygo.Dialog.Open(opts)
		if err != nil || len(paths) == 0 {
			return
		}
		data, err := importTaskMgrIcon(paths[0])
		a.post(func() {
			if err == nil {
				err = a.setTaskMgrIcon(data)
			}
			if err != nil {
				a.toast = fmt.Sprintf(tl("更换图标失败：%s"), tl(err.Error()))
			}
			a.redraw()
		})
	}()
}

// setTaskMgrIcon keeps data as the icon and shows it on the windows and the
// tray at once; nil goes back to the app's own.
func (a *app) setTaskMgrIcon(data []byte) error {
	h := a.hostApp()
	var icon *taskMgrIcon
	file := taskMgrIconFile(h.settingsFile)
	if data == nil {
		if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	} else {
		var err error
		if icon, err = newTaskMgrIcon(data); err != nil {
			return err
		}
		if err := atomicfile.Write(file, data, 0o644); err != nil {
			return err
		}
	}
	h.taskMgrIcon = icon
	h.syncAllWindows()
	changed := onOff(runtime.GOOS == "darwin", "已更换 Dock 和菜单栏图标", "已更换窗口、任务栏和托盘图标")
	a.toast = tl(onOff(icon != nil, changed, "已恢复默认图标"))
	return nil
}

// taskMgrIconPNG is the user's icon as kept on disk, nil without one.
func (a *app) taskMgrIconPNG() []byte {
	if icon := a.hostApp().taskMgrIcon; icon != nil {
		return icon.png
	}
	return nil
}

func (a *app) taskMgrIconRow(s *settingsUI) {
	c, icon := s.c, a.hostApp().taskMgrIcon
	note := "可选图片、.ico 或从 .exe 提取。窗口、任务栏和托盘立即更换，任务管理器在重启应用后更换"
	if runtime.GOOS == "darwin" {
		note = "可选图片、.ico 或从 .exe 提取，Dock 和菜单栏图标立即更换"
	}
	s.row("自定义图标", note, func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			shown := logo
			if icon != nil {
				shown = icon.bitmap
			}
			ui.Image(c, shown).Size(24, 24).Fit(ui.Contain)
			if ui.Button(c.Key("taskMgrIconPick"), tl("选择图标")).Clicked() {
				a.pickTaskMgrIcon()
			}
			if icon != nil && ui.Button(c.Key("taskMgrIconReset"), tl("恢复默认图标")).Clicked() {
				if err := a.setTaskMgrIcon(nil); err != nil {
					a.toast = fmt.Sprintf(tl("更换图标失败：%s"), err.Error())
				}
			}
		})
	})
}
