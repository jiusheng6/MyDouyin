package media

import (
	"errors"
	"fmt"
	"log"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	wininet             = windows.NewLazySystemDLL("wininet.dll")
	internetOpen        = wininet.NewProc("InternetOpenW")
	internetSetOption   = wininet.NewProc("InternetSetOptionW")
	internetCloseHandle = wininet.NewProc("InternetCloseHandle")

	mfProxyState   loopbackProxyState
	mfProxySession winINetSession // accessed only under mfProxyState's lock
)

// SyncLoopbackProxy runs at startup and before each local stream. MF can
// open its own Internet sessions for HLS segments after resolving the
// playlist through our no-proxy locator (#772).
func SyncLoopbackProxy() {
	err := mfProxyState.sync(func() (loopbackProxyConfig, error) {
		s, err := readInternetProxySettings()
		if err != nil {
			return loopbackProxyConfig{}, err
		}
		return manualLoopbackProxy(s.server, s.override, s.pac, s.detect), nil
	}, mfProxySession.apply)
	if err != nil {
		log.Printf("media: WinINet loopback proxy: %v", err)
	}
}

const (
	openPreconfig        = 0
	optionRefresh        = 37
	optionPerConnection  = 75
	perConnFlags         = 1
	perConnProxyServer   = 2
	perConnProxyBypass   = 3
	perConnAutoConfigURL = 4
	proxyTypeDirect      = 1
	proxyTypeProxy       = 2
	proxyTypeAutoURL     = 4
	proxyTypeAutoDetect  = 8
)

// INTERNET_PER_CONN_OPTIONW's union holds a DWORD, LPWSTR or FILETIME.
type internetOption struct {
	key   uint32
	value uint64
}

type internetOptionList struct {
	size          uint32
	connection    *uint16
	count, failed uint32
	options       *internetOption
}

type winINetSession uintptr

func (h *winINetSession) apply(c loopbackProxyConfig) error {
	if c.server == "" {
		if *h == 0 {
			return nil
		}
		// REFRESH can update just this handle. Restore the current system
		// options on the process as well, or new MF sessions can inherit
		// the old manual proxy after it has been disabled or switched to PAC.
		current, err := readInternetProxySettings()
		if err != nil {
			return err
		}
		if err := h.configure(current); err != nil {
			return err
		}
		if err := h.set(optionRefresh, nil, 0); err != nil {
			return err
		}
		internetCloseHandle.Call(uintptr(*h))
		*h = 0
		log.Print("media: refreshed WinINet proxy from system settings")
		return nil
	}
	if *h == 0 {
		for _, proc := range []*windows.LazyProc{internetOpen, internetSetOption, internetCloseHandle} {
			if err := proc.Find(); err != nil {
				return err
			}
		}
		agent, _ := windows.UTF16PtrFromString("MyDouyin")
		session, _, err := internetOpen.Call(uintptr(unsafe.Pointer(agent)), openPreconfig, 0, 0, 0)
		if session == 0 {
			return fmt.Errorf("InternetOpenW: %w", err)
		}
		*h = winINetSession(session)
	}
	if err := h.configure(internetProxySettings{server: c.server, override: c.bypass}); err != nil {
		return err
	}
	log.Print("media: applied WinINet loopback bypass for this process")
	return nil
}

func (h winINetSession) configure(s internetProxySettings) error {
	var pins runtime.Pinner
	defer pins.Unpin()
	options, err := proxyOptions(s, &pins)
	if err != nil {
		return err
	}
	list := internetOptionList{count: uint32(len(options)), options: &options[0]}
	list.size = uint32(unsafe.Sizeof(list))
	return h.set(optionPerConnection, unsafe.Pointer(&list), uintptr(list.size))
}

func proxyOptions(c internetProxySettings, pins *runtime.Pinner) ([4]internetOption, error) {
	flags := uint64(proxyTypeDirect)
	if c.server != "" {
		flags |= proxyTypeProxy
	}
	if c.pac != "" {
		flags |= proxyTypeAutoURL
	}
	if c.detect {
		flags |= proxyTypeAutoDetect
	}
	opts := [4]internetOption{{perConnFlags, flags}, {key: perConnProxyServer}, {key: perConnProxyBypass}, {key: perConnAutoConfigURL}}
	for i, s := range []string{c.server, c.override, c.pac} {
		p, err := windows.UTF16PtrFromString(s)
		if err != nil {
			return opts, err
		}
		pins.Pin(p) // The union's integer representation hides the pointer from Go.
		opts[i+1].value = uint64(uintptr(unsafe.Pointer(p)))
	}
	return opts, nil
}

// Option 75 affects the whole process on an InternetOpen handle, but writes
// system settings on NULL. Never fall back to NULL, even on open failure.
// https://learn.microsoft.com/windows/win32/wininet/option-flags
func (h winINetSession) set(option uintptr, data unsafe.Pointer, size uintptr) error {
	if h == 0 {
		return errors.New("refusing to set global WinINet options")
	}
	if ok, _, err := internetSetOption.Call(uintptr(h), option, uintptr(data), size); ok == 0 {
		return fmt.Errorf("InternetSetOptionW(%d): %w", option, err)
	}
	return nil
}
