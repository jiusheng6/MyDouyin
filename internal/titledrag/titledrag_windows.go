// Package titledrag keeps a window drawing while its title bar is pressed.
package titledrag

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	wmCancelMode     = 0x001F
	wmNCLButtonDown  = 0x00A1
	wmNCDestroy      = 0x0082
	wmSysCommand     = 0x0112
	wmMouseMove      = 0x0200
	wmLButtonUp      = 0x0202
	wmCaptureChanged = 0x0215

	htCaption  = 2
	scDragMove = 0xF010 | htCaption // SC_MOVE by the mouse, its button already down
	mkLButton  = 0x0001
	smCxDrag   = 68
	smCyDrag   = 69
	subclassID = 0x4D594452
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	comctl32 = windows.NewLazySystemDLL("comctl32.dll")

	procGetCursorPos     = user32.NewProc("GetCursorPos")
	procGetSystemMetrics = user32.NewProc("GetSystemMetrics")
	procReleaseCapture   = user32.NewProc("ReleaseCapture")
	procSendMessageW     = user32.NewProc("SendMessageW")
	procSetCapture       = user32.NewProc("SetCapture")

	procDefSubclassProc      = comctl32.NewProc("DefSubclassProc")
	procRemoveWindowSubclass = comctl32.NewProc("RemoveWindowSubclass")
	procSetWindowSubclass    = comctl32.NewProc("SetWindowSubclass")
)

type point struct{ X, Y int32 }

// pressed is where the title bar of each window was pressed, until the
// pointer moves far enough to drag it or the button lifts. Windows are only
// touched on their own thread, the app's one.
var pressed = map[uintptr]point{}

var subclassProc uintptr // message as the system calls it, made once: callbacks are never freed

// Install has hwnd start the system's move once the pointer moves, not as its
// title bar is pressed: DefWindowProc answers WM_NCLBUTTONDOWN on a caption
// only after it has seen the pointer move, the button lift or half a second
// pass, and handles no other message meanwhile, so a click there froze the
// videos and the danmaku drawn on that thread (#2006). Call it on hwnd's
// thread.
func Install(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	if subclassProc == 0 {
		subclassProc = windows.NewCallback(message)
	}
	ok, _, _ := procSetWindowSubclass.Call(hwnd, subclassProc, subclassID, 0)
	return ok != 0
}

func message(hwnd, msg, wp, lp, id, _ uintptr) uintptr {
	from, held := pressed[hwnd]
	switch msg {
	case wmNCLButtonDown:
		if wp == htCaption {
			pressed[hwnd] = cursor()
			procSetCapture.Call(hwnd)
			return 0
		}
	case wmMouseMove:
		if held {
			if wp&mkLButton == 0 {
				release(hwnd)
			} else if at := cursor(); dragged(from, at, metric(smCxDrag), metric(smCyDrag)) {
				release(hwnd)
				procSendMessageW.Call(hwnd, wmSysCommand, scDragMove, 0)
			}
			return 0
		}
	case wmLButtonUp:
		if held {
			release(hwnd)
			return 0
		}
	case wmCancelMode, wmCaptureChanged:
		delete(pressed, hwnd)
	case wmNCDestroy:
		delete(pressed, hwnd)
		procRemoveWindowSubclass.Call(hwnd, subclassProc, id)
	}
	r, _, _ := procDefSubclassProc.Call(hwnd, msg, wp, lp)
	return r
}

func release(hwnd uintptr) {
	delete(pressed, hwnd)
	procReleaseCapture.Call()
}

func dragged(from, to point, dx, dy int32) bool {
	return max(to.X-from.X, from.X-to.X) >= dx || max(to.Y-from.Y, from.Y-to.Y) >= dy
}

func cursor() point {
	var p point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	return p
}

func metric(i uintptr) int32 {
	v, _, _ := procGetSystemMetrics.Call(i)
	return int32(v)
}
