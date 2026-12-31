package app

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"douyin/internal/dy"
	"douyin/internal/securestore"
)

func loginCookies(session string) []dy.Cookie {
	return []dy.Cookie{{Name: "sessionid", Value: session, Domain: ".douyin.com", Path: "/"}}
}

// newTabAccountsApp is a browser-mode app with 大号 the default account and 小号
// kept beside it, each logged in on its own session. Douyin answers with the
// session asked as.
func newTabAccountsApp(t *testing.T) (a *app, dir string) {
	t.Helper()
	dir = filepath.Join(t.TempDir(), "Douyin")
	tr := &http.Transport{}
	tr.RegisterProtocol("https", dyPasteMockRT(func(r *http.Request) (*http.Response, error) {
		id := "none"
		if ck, err := r.Cookie("sessionid"); err == nil {
			id = ck.Value
		}
		body := `{"status_code":0,"user":{"uid":"` + id + `","sec_uid":"` + id + `","nickname":"` + id + `"}}`
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	}))
	c, err := dy.NewAt(dir, tr)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SaveCookies(loginCookies("big")); err != nil {
		t.Fatal(err)
	}
	was := douyinAccountCookies
	douyinAccountCookies = func(session string) ([]dy.Cookie, error) {
		return loginCookies(map[string]string{"": "big", "s2": "small"}[session]), nil
	}
	t.Cleanup(func() { douyinAccountCookies = was })

	a, _, _ = newTestBrowserApp()
	a.c, a.signedIn, a.me = c, true, dy.User{ID: "big", UID: "big", Name: "大号"}
	a.web.a = a
	a.accounts = dy.Accounts{List: []dy.Account{{SecUID: "big", Name: "大号"}, {Session: "s2", SecUID: "small", Name: "小号"}}}
	a.bindDouyin(c)
	a.setBrowserMode(true)
	return a, dir
}

func diskSession(t *testing.T, file string) string {
	t.Helper()
	b, err := securestore.ReadFile(file)
	if err != nil {
		if os.IsNotExist(err) {
			return ""
		}
		t.Fatal(err)
	}
	for _, s := range []string{"big", "small"} {
		if strings.Contains(string(b), `"`+s+`"`) {
			return s
		}
	}
	return string(b)
}

// waitTabs runs what is posted until check holds.
func waitTabs(t *testing.T, a *app, what string, check func() bool) {
	t.Helper()
	for deadline := time.Now().Add(giveUp); !check(); {
		if time.Now().After(deadline) {
			t.Fatalf("never: %s", what)
		}
		select {
		case fn := <-a.posted:
			fn()
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// openSmallTab opens a second tab and has it go on as 小号.
func openSmallTab(t *testing.T, a *app) *browserTab {
	t.Helper()
	tab := a.openModeBrowserTab(modeDouyin, false)
	a.switchAccount("s2")
	waitTabs(t, a, "the tab on 小号", func() bool { return a.acctSession() == "s2" })
	return tab
}

func asks(t *testing.T, c *dy.Client) string {
	t.Helper()
	u, err := c.Self()
	if err != nil {
		t.Fatal(err)
	}
	return u.ID
}

func TestTabsKeepTheirAccountsApart(t *testing.T) {
	a, dir := newTabAccountsApp(t)
	first := a.browser.tabs[0]
	big := a.c
	second := openSmallTab(t, a)
	small := a.c
	if small == big || asks(t, small) != "small" || asks(t, big) != "big" {
		t.Fatal("the two tabs ask Douyin as one account")
	}
	if !a.signedIn || a.me.ID != "" {
		t.Fatalf("小号's tab shows %q, signed in %v", a.me.ID, a.signedIn)
	}
	if got, other := diskSession(t, filepath.Join(dir, "cookies.json")), diskSession(t, filepath.Join(dir, "accounts", "s2", "cookies.json")); got != "big" || other != "small" {
		t.Fatalf("on disk: the default login %q, 小号's %q", got, other)
	}

	// What 小号's tab asks lands on 小号, though 大号's shows when it comes.
	a.loadAccount()
	a.activateBrowserTab(first.id)
	if a.c != big || a.me.ID != "big" {
		t.Fatalf("back on the first tab as %q", a.me.ID)
	}
	waitTabs(t, a, "小号's answer kept for its tab", func() bool { return len(a.dyAside[second.login].landing) > 0 })
	if a.me.ID != "big" {
		t.Fatalf("小号's answer made the first tab %q", a.me.ID)
	}
	// A tab opened in the background from 大号's is 大号's.
	if bg := a.openModeBrowserTab(modeDouyin, true); bg.login != nil {
		t.Fatal("a tab opened from 大号's is on another account")
	}
	a.activateBrowserTab(second.id)
	waitTabs(t, a, "小号's answer on its tab", func() bool { return a.me.ID == "small" })
	if a.accounts.Current != "" {
		t.Fatalf("a switch in one of two tabs made %q the default", a.accounts.Current)
	}
}

func TestLastTabsAccountBecomesTheDefault(t *testing.T) {
	for _, how := range []string{"the other tab closed", "tabs turned off"} {
		t.Run(how, func(t *testing.T) {
			a, dir := newTabAccountsApp(t)
			first := a.browser.tabs[0]
			def := a.c
			openSmallTab(t, a)
			page := a.cur()
			a.keepLastAccount()
			if a.acctBusy {
				t.Fatal("two tabs open, and the default account changes")
			}
			if how == "tabs turned off" {
				a.setBrowserMode(false)
			} else {
				a.closeBrowserTab(first.id)
			}
			a.keepLastAccount()
			waitTabs(t, a, "小号 the default", func() bool { return a.accounts.Current == "s2" && a.dyUse == nil })
			if a.c != def || asks(t, a.c) != "small" || a.cur() != page {
				t.Fatal("the app does not go on as 小号, on the page it was")
			}
			if got := diskSession(t, filepath.Join(dir, "cookies.json")); got != "small" {
				t.Fatalf("the login kept for the next launch is %q", got)
			}
			if saved := def.Accounts(); saved.Current != "s2" || len(saved.List) != 2 {
				t.Fatalf("accounts kept: %+v", saved)
			}
			if how == "the other tab closed" { // and comes back on its own account
				a.reopenClosedBrowserTab()
				if a.acctSession() != "" || asks(t, a.c) != "big" {
					t.Fatal("大号's tab, reopened, is on another account")
				}
			}
		})
	}
}

func TestTabAccountsComeBackAfterARestart(t *testing.T) {
	a, _ := newTabAccountsApp(t)
	openSmallTab(t, a)
	tabs, groups, active := a.browserExportSavedSession()
	if len(tabs) != 2 || tabs[0].Account != "" || tabs[1].Account != "small" {
		t.Fatalf("saved tabs: %+v", tabs)
	}

	b, _ := newTabAccountsApp(t)
	tabs = append(tabs, browserSavedTab{Mode: "douyin", Account: "removed since"})
	b.browserRestoreSavedSession(tabs, groups, active)
	if b.acctSession() != "s2" || b.browser.tabs[0].login != nil || b.browser.tabs[2].login != nil {
		t.Fatalf("restored on %q", b.acctSession())
	}
}
