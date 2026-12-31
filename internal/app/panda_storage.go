package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var errInvalidPandaLogin = errors.New("invalid PandaLive login data")

// pandaLoginPath is where this profile keeps the login, "" without a profile.
func (a *app) pandaLoginPath() string {
	if a.liveDir() == "" {
		return ""
	}
	return filepath.Join(a.liveDir(), pandaLoginFile)
}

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
	return writePandaLoginFile(path, plain)
}

func loadPandaLogin(path string) ([]*http.Cookie, error) {
	plain, err := readPandaLoginFile(path)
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
