package app

import (
	"net/http"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo"

	"douyin/internal/companion"
	"douyin/internal/dy"
)

// A login synced from another computer, or pasted, takes the place of the one
// the page holds. Left there, the old one came back over it (#1590).
func TestALoginFromElsewhereReplacesThePages(t *testing.T) {
	dir := t.TempDir()
	c, err := dy.NewAt(dir, &http.Transport{})
	if err != nil {
		t.Fatal(err)
	}
	// The page's store as WebKit keeps it: a cookie without the HttpOnly mark
	// does not replace one with it (measured on macOS 27, 2026-12-26).
	jar := []mygo.Cookie{
		{Name: "sessionid", Value: "old", Domain: ".douyin.com", Path: "/", HTTPOnly: true},
		{Name: "ttwid", Value: "device", Domain: ".douyin.com", Path: "/", HTTPOnly: true},
	}
	oldRead, oldSet, oldDelete, oldWrite := readDouyinWebCookies, setOverseasCookie, deleteOverseasCookie, dyPasteWriteWebCookiesFn
	t.Cleanup(func() {
		readDouyinWebCookies, setOverseasCookie, deleteOverseasCookie, dyPasteWriteWebCookiesFn = oldRead, oldSet, oldDelete, oldWrite
	})
	at := func(ck mygo.Cookie) int {
		return slices.IndexFunc(jar, func(k mygo.Cookie) bool { return k.Name == ck.Name && k.Domain == ck.Domain })
	}
	readDouyinWebCookies = func(*mygo.Session) ([]mygo.Cookie, error) { return slices.Clone(jar), nil }
	setOverseasCookie = func(_ mygo.CookiesModule, ck mygo.Cookie) error {
		if i := at(ck); i < 0 {
			jar = append(jar, ck)
		} else if ck.HTTPOnly || !jar[i].HTTPOnly {
			jar[i] = ck
		}
		return nil
	}
	deleteOverseasCookie = func(_ mygo.CookiesModule, ck mygo.Cookie) error {
		jar = slices.Delete(jar, at(ck), at(ck)+1)
		return nil
	}
	dyPasteWriteWebCookiesFn = func(_ *app, session string, cs []mygo.Cookie) error { // without its window
		return replaceDouyinWebLogin(douyinSession(session), cs)
	}

	a := &app{c: c, settingsFile: filepath.Join(dir, "settings.json")}
	files := []companion.File{{Path: "Douyin/cookies.json", Data: []byte(`[{"name":"sessionid","value":"synced","domain":".douyin.com","path":"/"}]`)}}
	if _, _, _, _, err := a.importPCCompanionFilesWithCleanup(files, pcCompanionSettings{}, nil, false, false); err != nil {
		t.Fatal(err)
	}
	got := dyCookies(jar)
	if sessionID(got) != "synced" || !slices.ContainsFunc(got, func(k dy.Cookie) bool { return k.Name == "ttwid" && k.Value == "device" }) {
		t.Fatalf("the page holds %+v, want the synced login on the same device", got)
	}
}
