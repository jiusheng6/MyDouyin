package app

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"log"
	"runtime"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"golang.org/x/image/draw"
)

// appIcons are the mode icons 应用图标 offers (#1650); the first is the app's
// own.
var appIcons = []struct {
	name string
	logo []byte
}{
	{"抖音", logoPNG},
	{"红果", hongguoLogoPNG},
	{"TikTok", tiktokLogoPNG},
	{"B站", biliLogoPNG},
	{"YouTube", youtubeLogoPNG},
	{"人人视频", renrenLogoPNG},
	{"MyTV", tvboxLogoPNG},
	{"番茄小说", fanqieLogoPNG},
	{"喜马拉雅", ximalayaLogoPNG},
	{"MyLive", liveLogoPNG},
}

// appIconPresets are appIcons at taskMgrIconSize, and appIconBitmaps as the
// settings show them.
var (
	appIconPresets = sync.OnceValue(func() []*image.NRGBA {
		presets := make([]*image.NRGBA, len(appIcons))
		for i, icon := range appIcons {
			img, err := png.Decode(bytes.NewReader(icon.logo))
			if err != nil {
				panic(err)
			}
			presets[i] = squareIcon(img, taskMgrIconSize)
		}
		return presets
	})
	appIconBitmaps = sync.OnceValue(func() []*ui.Bitmap {
		bitmaps := make([]*ui.Bitmap, len(appIcons))
		for i, icon := range appIcons {
			bitmaps[i] = mustDecodeBitmap(icon.logo)
		}
		return bitmaps
	})
)

// appIconPresetOf finds a saved icon among the presets by its pixels: another
// version of the app may compress the same PNG otherwise.
func appIconPresetOf(img image.Image) int {
	saved, ok := img.(*image.NRGBA)
	if !ok {
		return 0
	}
	for i, preset := range appIconPresets() {
		if i > 0 && bytes.Equal(saved.Pix, preset.Pix) {
			return i
		}
	}
	return 0
}

// pickAppIcon makes preset i the app's icon.
func (a *app) pickAppIcon(i int) {
	var data []byte
	var err error
	if i > 0 {
		var buf bytes.Buffer
		err = png.Encode(&buf, appIconPresets()[i])
		data = buf.Bytes()
	}
	if err == nil {
		err = a.setTaskMgrIcon(data)
	}
	if err != nil {
		a.toast = fmt.Sprintf(tl("更换图标失败：%s"), err.Error())
	}
}

func (a *app) appIconRow(s *settingsUI) {
	icon := a.hostApp().taskMgrIcon
	note := "使用内置模式的图标。窗口、任务栏和托盘立即更换，任务管理器在重启应用后更换"
	if runtime.GOOS == "darwin" {
		note = "使用内置模式的图标，Dock 和菜单栏图标立即更换"
	}
	s.row("应用图标", note, func() {
		ui.Row(s.c.Key("appIcons")).Width(5 * 64).Shrink(0).Wrap().Children(func() {
			for i, preset := range appIcons {
				current := icon == nil && i == 0 || icon != nil && i > 0 && icon.preset == i
				label := fmt.Sprintf(tl(onOff(current, "%s图标（当前）", "%s图标")), tl(preset.name))
				b := ui.ButtonBase(s.c.Key(fmt.Sprintf("appIcon%d", i))).Column().Size(64, 62).Gap(4).Radius(10).
					AlignItems(ui.Center).Justify(ui.Center).Label(rawStr(label))
				switch {
				case current:
					b.Background(pal.accent.Alpha(0.14)).Border(1.5, pal.accent)
				case b.Hovered() || b.FocusVisible():
					b.Background(pal.press)
				}
				b.Children(func() {
					ui.Image(s.c, appIconBitmaps()[i]).Size(32, 32).Fit(ui.Contain)
					ui.Text(s.c, tl(preset.name)).FontSize(11).SingleLine().TextColor(onOff(current, pal.text, pal.muted))
				})
				if b.Clicked() && !current {
					a.pickAppIcon(i)
				}
			}
		})
	})
}

// syncDockIcon gives macOS' Dock, which has no icons of windows, the icon in
// use. The mode icons get the room Apple's grid leaves around an app's.
func (a *app) syncDockIcon() {
	h := a.hostApp()
	if runtime.GOOS != "darwin" || h.win == nil {
		return
	}
	data := h.windowIcon()
	if h.taskMgrIcon != nil && h.taskMgrIcon.preset > 0 {
		const room = taskMgrIconSize * 100 / 1024
		dock := image.NewNRGBA(image.Rect(0, 0, taskMgrIconSize, taskMgrIconSize))
		preset := appIconPresets()[h.taskMgrIcon.preset]
		draw.CatmullRom.Scale(dock, dock.Bounds().Inset(room), preset, preset.Bounds(), draw.Src, nil)
		var buf bytes.Buffer
		if err := png.Encode(&buf, dock); err != nil {
			log.Printf("douyin: dock icon: %v", err)
			return
		}
		data = buf.Bytes()
	}
	if err := mygo.App.Dock.SetIcon(data); err != nil {
		log.Printf("douyin: dock icon: %v", err)
	}
}
