package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"douyin/internal/dy"
	"douyin/internal/tiktok"
)

type ttIdentityAPI struct {
	fakeTTAPI
	self, profile dy.User
	err           error
	lookups       []string
}

func (a *ttIdentityAPI) Self() (dy.User, error) { return a.self, a.err }
func (a *ttIdentityAPI) Profile(handle string) (dy.User, error) {
	a.lookups = append(a.lookups, handle)
	return a.profile, nil
}

func TestTikTokCommentAuthor(t *testing.T) {
	e := &env{}
	c := dy.Comment{ID: "1", Author: "Reader", AuthorID: "MS4w_reader", AuthorHandle: "reader"}
	got := shortComment(e, ModeTikTok, c)
	if got.AuthorID != c.AuthorID || got.AuthorHandle != c.AuthorHandle {
		t.Fatalf("commenter link lost: %+v", got)
	}
	if other := shortComment(e, ModeDouyin, c); other.AuthorID != "" || other.AuthorHandle != "" {
		t.Fatal("unexpected change to another platform")
	}
	c.AuthorID = c.AuthorHandle
	if shortComment(e, ModeTikTok, c).AuthorID != "" {
		t.Fatal("do not navigate using the handle as a creator ID")
	}
}

func TestTikTokVerifiedIdentity(t *testing.T) {
	root := t.TempDir()
	key := filepath.Join(root, "key")
	if err := os.WriteFile(key, bytes.Repeat([]byte{7}, 32), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := tiktok.OpenWebCookieStore(root, key)
	if err != nil {
		t.Fatal(err)
	}
	const avatar = "https://p16.tiktokcdn.com/avatar.jpg?x-expires=123&x-signature=test"
	const secret = "synthetic-login"
	api := &ttIdentityAPI{self: dy.User{
		ID: "MS4w_first", UID: "778899", Name: "Reader", Handle: "reader", Avatar: avatar,
	}}
	e := &env{token: "private-core-token", settings: openSettings(filepath.Join(root, "settings.json")), events: &events{}, tiktokStore: store}
	open := func() *ttMode {
		a, err := newTTMode(e)
		if err != nil {
			t.Fatal(err)
		}
		m := a.(*ttMode)
		m.testAPI = api
		t.Cleanup(m.Close)
		return m
	}
	m := open()
	st, err := m.ImportAuth(t.Context(), []byte("sessionid="+secret))
	if err != nil || st.Account != "Reader" || st.AuthorID != api.self.ID || st.Handle != api.self.Handle || !st.CanImport || !st.SignedIn {
		t.Fatal("missing imported profile", err)
	}
	// Only the encrypted login survives a restart. The existing authenticated
	// verifier must recover the current profile without importing anything.
	m = open()
	c := &Core{env: e, modes: map[Mode]*lazyMode{ModeTikTok: {mode: ModeTikTok, a: m}}}
	c.sync = newWebDAVSync(c)
	handler := c.routes()
	call := func(method, path string, status int) []byte {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1/auth/"+path, nil)
		r.Header.Set("Authorization", "Bearer "+e.token)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s: HTTP %d", path, w.Code)
		}
		for _, forbidden := range []string{secret, "sessionid", e.token, api.self.UID} {
			if forbidden != "" && strings.Contains(w.Body.String(), forbidden) {
				t.Fatal("non-public account fields in auth response")
			}
		}
		return w.Body.Bytes()
	}
	status := func() AuthState {
		t.Helper()
		var result struct{ Modes map[Mode]AuthState }
		if err := json.Unmarshal(call("GET", "status", 200), &result); err != nil {
			t.Fatal(err)
		}
		return result.Modes[ModeTikTok]
	}
	pending := AuthState{SignedIn: true, CanImport: true}
	if status() != pending {
		t.Fatal("restored unverified profile")
	}
	call("POST", "tiktok/verified", 200)
	if status() != st || len(api.lookups) != 0 {
		t.Fatal("failed to recover verified profile directly from Self")
	}
	u, err := url.Parse(st.Avatar)
	if err != nil || u.Host != "" || u.Path != "/api/v1/image" || u.Query().Get("source") != "tiktok" ||
		u.Query().Get("url") != avatar || u.Query().Has("token") {
		t.Fatal("avatar not scoped to the gateway")
	}
	api.err = errors.New(secret)
	call("POST", "tiktok/verified", 502)
	if status() != pending {
		t.Fatal("profile retained after verification failure")
	}
	api.err = nil
	api.self = dy.User{ID: "second", Handle: "second", UID: "12121", Avatar: "https://nottiktokcdn.com/photo"}
	api.profile = dy.User{ID: "MS4w_other", UID: "999", Avatar: avatar}
	if _, err := m.ImportAuth(t.Context(), []byte("sessionid=synthetic-second")); err != nil {
		t.Fatal("account switch", err)
	}
	if got := status(); got.AuthorID != "" || got.Account != "second" || got.Avatar != "" {
		t.Fatal("used a handle, unrelated identity or foreign avatar")
	}
	api.profile = dy.User{ID: "MS4w_second", UID: api.self.UID, Handle: "second", Avatar: avatar}
	call("POST", "tiktok/verified", 200)
	if got := status(); got.AuthorID != api.profile.ID || got.Handle != "second" || got.Avatar != st.Avatar || len(api.lookups) != 2 || api.lookups[1] != "second" {
		t.Fatal("missing author ID after matching account lookup")
	}
	api.err = tiktok.ErrNeedLogin
	call("POST", "tiktok/verified", 401)
	if status() != pending || len(api.lookups) != 2 {
		t.Fatal("retained or resolved identity after login expiry")
	}
	api.err = nil
	call("POST", "tiktok/verified", 200)
	call("POST", "tiktok/logout", 200)
	if status() != (AuthState{CanImport: true}) {
		t.Fatal("logout retained identity")
	}
}
