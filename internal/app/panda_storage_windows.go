//go:build windows

package app

import (
	"io"
	"os"
	"slices"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	pandaLoginFile     = "pandalive-login.dpapi"
	maxPandaLoginBytes = 1 << 20
)

// Use DPAPI's current-user scope and a purpose-specific entropy value so other
// saved credentials cannot be interpreted as a PandaLive session.
func pandaLoginDPAPI(data []byte, protect bool) ([]byte, error) {
	if len(data) == 0 || len(data) > maxPandaLoginBytes {
		return nil, errInvalidPandaLogin
	}
	purpose := []byte("MyDouyin.PandaLive.Cookies.v1")
	entropy := windows.DataBlob{Size: uint32(len(purpose)), Data: &purpose[0]}
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	var out windows.DataBlob
	var err error
	if protect {
		err = windows.CryptProtectData(&in, nil, &entropy, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, &entropy, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil {
		return nil, err
	}
	if out.Data == nil {
		return nil, errInvalidPandaLogin
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	buf := unsafe.Slice(out.Data, out.Size)
	defer clear(buf)
	if len(buf) == 0 || len(buf) > maxPandaLoginBytes {
		return nil, errInvalidPandaLogin
	}
	return slices.Clone(buf), nil
}

func writePandaLoginFile(path string, plain []byte) error {
	sealed, err := pandaLoginDPAPI(plain, true)
	if err != nil {
		return err
	}
	return writeFileAtomicSynced(path, sealed, 0o600)
}

func readPandaLoginFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sealed, err := io.ReadAll(io.LimitReader(f, maxPandaLoginBytes+1))
	if err != nil {
		return nil, err
	}
	return pandaLoginDPAPI(sealed, false)
}
