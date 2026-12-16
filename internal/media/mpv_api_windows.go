package media

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/windows"
)

// Minimal libmpv client ABI, include/mpv/{client,render}.h. No callbacks
// into Go, child window or external player process are needed.
type mpvAPI struct {
	version      func() uint32
	create       func() uintptr
	init         func(uintptr) int32
	destroy      func(uintptr)
	option       func(uintptr, string, string) int32
	set          func(uintptr, string, string) int32
	get          func(uintptr, string, int32, unsafe.Pointer) int32
	observe      func(uintptr, uint64, string, int32) int32
	command      func(uintptr, uint64, **byte) int32
	event        func(uintptr, float64) *mpvEvent
	renderCreate func(*uintptr, uintptr, *mpvParam) int32
	renderUpdate func(uintptr) uint64
	renderFrame  func(uintptr, *mpvParam) int32
	renderFree   func(uintptr)
}

type mpvParam struct {
	kind int32
	data unsafe.Pointer
}
type mpvEvent struct {
	id, code int32
	tag      uint64
	data     unsafe.Pointer
}
type mpvProperty struct {
	name   *byte
	format int32
	data   unsafe.Pointer
}

const (
	mpvString     = 1
	mpvFlag       = 3
	mpvInt        = 4
	mpvDouble     = 5
	mpvRenderAPI  = 1
	mpvSkipRender = 13
	mpvSWSize     = 17
	mpvSWFormat   = 18
	mpvSWStride   = 19
	mpvSWPointer  = 20
)

// Only load the sidecar belonging to this executable. Neither PATH nor the
// current working directory is searched, including for its dependencies.
var mpvLibrary = sync.OnceValue(func() *mpvAPI {
	if runtime.GOARCH != "amd64" {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	path := filepath.Join(filepath.Dir(exe), "libmpv", "libmpv-2.dll")
	dll, err := windows.LoadLibraryEx(path, 0, windows.LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR|windows.LOAD_LIBRARY_SEARCH_SYSTEM32)
	if err != nil {
		return nil
	}
	a := new(mpvAPI)
	for name, target := range map[string]any{
		"mpv_client_api_version": &a.version, "mpv_create": &a.create, "mpv_initialize": &a.init,
		"mpv_terminate_destroy": &a.destroy, "mpv_set_option_string": &a.option,
		"mpv_set_property_string": &a.set, "mpv_get_property": &a.get, "mpv_observe_property": &a.observe,
		"mpv_command_async": &a.command, "mpv_wait_event": &a.event,
		"mpv_render_context_create": &a.renderCreate, "mpv_render_context_update": &a.renderUpdate,
		"mpv_render_context_render": &a.renderFrame, "mpv_render_context_free": &a.renderFree,
	} {
		addr, err := windows.GetProcAddress(dll, name)
		if err != nil {
			windows.FreeLibrary(dll)
			return nil
		}
		purego.RegisterFunc(target, addr)
	}
	if a.version()>>16 != 2 {
		windows.FreeLibrary(dll)
		return nil
	}
	return a
})

func MPVAvailable() bool { return mpvLibrary() != nil }

func (l *Live) MPVPlayer() *MPVPlayer {
	l.mu.Lock()
	defer l.mu.Unlock()
	p, _ := l.vp.(*MPVPlayer)
	return p
}

func (a *mpvAPI) send(h uintptr, tag uint64, args ...string) error {
	argv := make([]*byte, len(args)+1)
	for i, arg := range args {
		value, err := windows.BytePtrFromString(arg)
		if err != nil {
			return errors.New("libmpv: invalid command argument")
		}
		argv[i] = value
	}
	// The vector form passes media locations literally, without parsing
	// quotes, semicolons, expansions or commands from filenames.
	code := a.command(h, tag, &argv[0])
	runtime.KeepAlive(argv)
	if code < 0 {
		return fmt.Errorf("libmpv: %s (%d)", args[0], code)
	}
	return nil
}
