package securestore

import (
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

func system() Sealer { return DPAPI("MyDouyin.Logins.v1") }

// DPAPI seals for the signed-in Windows user. The entropy, the app's own,
// keeps a tool that unprotects every blob it finds from opening these.
type DPAPI string

func makeDataBlob(b []byte) *windows.DataBlob {
	if len(b) == 0 {
		return &windows.DataBlob{}
	}
	return &windows.DataBlob{
		Size: uint32(len(b)),
		Data: &b[0],
	}
}

func (entropy DPAPI) Protect(plaintext []byte) ([]byte, error) {
	if len(plaintext) == 0 {
		return nil, errors.New("dpapi protect: empty input")
	}
	var out windows.DataBlob
	err := windows.CryptProtectData(
		makeDataBlob(plaintext),
		nil,
		makeDataBlob([]byte(entropy)),
		0,
		nil,
		windows.CRYPTPROTECT_UI_FORBIDDEN,
		&out,
	)
	if err != nil {
		return nil, fmt.Errorf("dpapi protect: %w", err)
	}
	return takeBlob(&out)
}

func (entropy DPAPI) Unprotect(ciphertext []byte) ([]byte, error) {
	if len(ciphertext) == 0 {
		return nil, errors.New("dpapi unprotect: empty input")
	}
	var out windows.DataBlob
	err := windows.CryptUnprotectData(
		makeDataBlob(ciphertext),
		nil,
		makeDataBlob([]byte(entropy)),
		0,
		nil,
		windows.CRYPTPROTECT_UI_FORBIDDEN,
		&out,
	)
	if err != nil {
		return nil, fmt.Errorf("dpapi unprotect: %w", err)
	}
	return takeBlob(&out)
}

// takeBlob copies what DPAPI returned, then clears and frees it.
func takeBlob(out *windows.DataBlob) ([]byte, error) {
	if out.Data == nil {
		return nil, errors.New("dpapi: empty output")
	}
	b := unsafe.Slice(out.Data, out.Size)
	got := append([]byte(nil), b...)
	clear(b)
	_, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	if len(got) == 0 {
		return nil, errors.New("dpapi: empty output")
	}
	return got, nil
}
