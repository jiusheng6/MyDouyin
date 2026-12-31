package core

import (
	"context"
	"slices"
	"testing"

	"douyin/internal/yt"
)

// fakeYTWeb keeps a web sign-in beside its TV logins, the web one in use while kept, as *yt.Client does.
type fakeYTWeb struct {
	*fakeYTAccounts
	cookie string
}

func (f *fakeYTWeb) SetWebCookie(_ context.Context, raw string) (yt.Account, error) {
	f.cookie = raw
	return f.CurrentAccount(), nil
}
func (f *fakeYTWeb) HasWebLogin() bool     { return f.cookie != "" }
func (f *fakeYTWeb) ClearWebCookie() error { f.cookie = ""; return nil }
func (f *fakeYTWeb) HasSession() bool      { return f.cookie != "" || f.fakeYTAccounts.HasSession() }
func (f *fakeYTWeb) CurrentAccount() yt.Account {
	if f.cookie != "" {
		return yt.Account{Name: "Web"}
	}
	return f.fakeYTAccounts.CurrentAccount()
}

// A web login takes over from the TV one, and choosing the TV one again takes over from it.
func TestYouTubeWebLoginBesideTVLogin(t *testing.T) {
	svc := &fakeYTWeb{fakeYTAccounts: &fakeYTAccounts{
		fakeYT: &fakeYT{}, saved: []yt.SavedAccount{{ID: "tv", Account: yt.Account{Name: "TV"}, Active: true}},
	}}
	m := &ytMode{e: &env{}, svc: svc, removed: map[string]bool{}}
	ctx := context.Background()
	active := func() (ids []string) {
		for _, a := range m.Accounts(ctx) {
			if a.Active {
				ids = append(ids, a.ID)
			}
		}
		return ids
	}
	login := func() {
		t.Helper()
		st, err := m.ImportAuth(ctx, []byte(`[{"name":"SAPISID","value":"s"},{"name":"LOGIN_INFO","value":"l"}]`))
		if err != nil || !st.SignedIn || st.Account != "Web" || svc.cookie != "SAPISID=s; LOGIN_INFO=l" {
			t.Fatalf("import: %+v %v, cookie %q", st, err, svc.cookie)
		}
	}
	login()
	if got := active(); !slices.Equal(got, []string{"web"}) || m.HistoryAccount() != "web" {
		t.Fatalf("active after the web login: %v, history of %q", got, m.HistoryAccount())
	}
	if err := m.SwitchAccount(ctx, "tv"); err != nil {
		t.Fatal(err)
	}
	if got := active(); !slices.Equal(got, []string{"tv"}) || svc.cookie != "" {
		t.Fatalf("active after choosing the TV login: %v, cookie %q", got, svc.cookie)
	}
	login()
	if err := m.Logout(ctx); err != nil {
		t.Fatal(err)
	}
	if got := active(); !slices.Equal(got, []string{"tv"}) {
		t.Fatalf("signing out of the web login left %v", got)
	}
}
