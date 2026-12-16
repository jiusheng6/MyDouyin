//go:build windows

package app

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const maxPandaLoginBytes = 1 << 20

var errInvalidPandaLogin = errors.New("invalid PandaLive login data")

func pandaLoginStorageAvailable() bool { return true }

// Recheck scope and expiry on both sides of storage. Preserve session cookies
// so the provider can ask the member API whether the session is still valid.
func pandaStoredCookies(cookies []*http.Cookie, now time.Time) []*http.Cookie {
	var kept []*http.Cookie
	for _, c := range cookies {
		if c == nil || c.Value == "" || c.MaxAge < 0 || c.Valid() != nil {
			continue
		}
		switch strings.ToLower(c.Domain) {
		case ".pandalive.co.kr", "api.pandalive.co.kr":
		default:
			continue
		}
		ck := *c
		ck.Raw, ck.RawExpires, ck.Unparsed = "", "", nil
		// Replaying a relative Max-Age on every launch would extend its lifetime.
		if ck.MaxAge > 0 {
			until := time.Unix(now.Unix()+int64(ck.MaxAge), int64(now.Nanosecond())).UTC()
			if ck.Expires.IsZero() || until.Before(ck.Expires) {
				ck.Expires = until
			}
			ck.MaxAge = 0
		}
		if !ck.Expires.IsZero() && (!ck.Expires.After(now) || ck.Expires.Year() > 9999) {
			continue
		}
		kept = append(kept, &ck)
	}
	return kept
}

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

func savePandaLogin(path string, cookies []*http.Cookie) error {
	kept := pandaStoredCookies(cookies, time.Now())
	if len(kept) == 0 {
		return errInvalidPandaLogin
	}
	plain, err := json.Marshal(kept)
	if err != nil {
		return errInvalidPandaLogin
	}
	defer clear(plain)
	sealed, err := pandaLoginDPAPI(plain, true)
	if err != nil {
		return err
	}
	return writeFileAtomicSynced(path, sealed, 0o600)
}

func loadPandaLogin(path string) ([]*http.Cookie, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, os.ErrNotExist
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sealed, err := io.ReadAll(io.LimitReader(f, maxPandaLoginBytes+1))
	if err != nil {
		return nil, err
	}
	plain, err := pandaLoginDPAPI(sealed, false)
	if err != nil {
		return nil, err
	}
	defer clear(plain)
	var cookies []*http.Cookie
	if err := json.Unmarshal(plain, &cookies); err != nil {
		return nil, errInvalidPandaLogin
	}
	return pandaStoredCookies(cookies, time.Now()), nil
}

func removePandaLogin(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
