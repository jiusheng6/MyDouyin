package titledrag

import (
	"runtime"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// A press on the caption comes straight back, and the button lifting ends it;
// without Install the press holds the thread until more input comes (#2006).
func TestPressReturnsAtOnce(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	class, _ := windows.UTF16PtrFromString("STATIC")
	const overlapped = 0x00CF0000
	hwnd, _, err := user32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class)), 0, overlapped, 0, 0, 200, 100, 0, 0, 0, 0)
	if hwnd == 0 {
		t.Skip("no window: ", err)
	}
	defer user32.NewProc("DestroyWindow").Call(hwnd)
	if !Install(hwnd) {
		t.Fatal("not installed")
	}
	post := user32.NewProc("PostMessageW")
	free := time.AfterFunc(time.Second, func() { post.Call(hwnd, wmLButtonUp, 0, 0) }) // ends a press that hangs
	defer free.Stop()
	start := time.Now()
	procSendMessageW.Call(hwnd, wmNCLButtonDown, htCaption, 0)
	if took := time.Since(start); took > 200*time.Millisecond {
		t.Fatalf("the press held the thread for %v", took)
	}
	capture := user32.NewProc("GetCapture")
	if got, _, _ := capture.Call(); got != hwnd {
		t.Fatalf("capture = %#x, want %#x", got, hwnd)
	}
	procSendMessageW.Call(hwnd, wmLButtonUp, 0, 0)
	if got, _, _ := capture.Call(); got != 0 || len(pressed) != 0 {
		t.Fatalf("still held: capture %#x, %v", got, pressed)
	}
}

func TestDragged(t *testing.T) {
	for _, tc := range []struct {
		to   point
		want bool
	}{{point{100, 100}, false}, {point{103, 97}, false}, {point{104, 100}, true}, {point{100, 96}, true}} {
		if got := dragged(point{100, 100}, tc.to, 4, 4); got != tc.want {
			t.Errorf("to %v = %v", tc.to, got)
		}
	}
}
