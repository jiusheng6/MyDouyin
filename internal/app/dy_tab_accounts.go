package app

import (
	"context"
	"slices"
	"sync/atomic"
	"time"

	"douyin/internal/dy"

	"github.com/egoist/mygo/ui"
)

// Browser tabs on Douyin accounts of their own (#1384).
//
// One account is the default: dy.Accounts.Current, whose client and page are
// the first window's from before there were tabs, and whose cookies are in
// Douyin's own folder. Every other account a tab is on is a dyLogin, with a
// client, a cookie folder and a WebView session apart. Tabs of one account
// share its login in every window: two pages would renew the account's
// signing keys against each other, and Douyin would end the session.
//
// A window's app holds the state of the account it shows (a.c, a.me, a.mine
// and the rest). useLogin trades it for another's as tabs change.

func init() {
	for zh, en := range map[string]string{
		"这个标签页已切换账号": "This tab switched accounts",
		"默认账号没保存：%s": "Default account not saved: %s",
	} {
		enText[zh] = en
	}
	forgetAccount = (*app).forgetSession
	showDefaultAccount = func(a *app) {
		t := a.openModeBrowserTab(modeDouyin, true)
		t.login, t.short = nil, nil
		a.activateBrowserTab(t.id)
	}
}

// Bound in init, as dmLoginChanged is, for keyActions reaches them:
// showDefaultAccount opens a tab on the default account, and forgetAccount is
// forgetSession.
var (
	showDefaultAccount func(*app)
	forgetAccount      func(*app, string)
)

// dyLogin is an account besides the default. It is its client's dy.Web, as
// the page moves when the account becomes the default.
type dyLogin struct {
	session  string // dy.Account.Session
	c        *dy.Client
	page     atomic.Pointer[web]
	keepFail bool // it could not be made the default: not tried again
}

func (l *dyLogin) Eval(ctx context.Context, js string) ([]byte, error) {
	return l.page.Load().Eval(ctx, js)
}

func (l *dyLogin) Load(ctx context.Context, url string, layout bool) error {
	return l.page.Load().Load(ctx, url, layout)
}

func (l *dyLogin) Cookies() ([]dy.Cookie, error) { return l.page.Load().Cookies() }

func (l *dyLogin) PrepareDouyinWrite() error { return l.page.Load().PrepareDouyinWrite() }

// dyAccountState is what a window holds of an account while it shows another.
type dyAccountState struct {
	gen      int  // acctGen
	started  bool // douyinStarted
	back     *string
	landing  []func() // answers that came meanwhile (accountPost)
	me       dy.User
	signedIn bool
	mine     map[string]*page
	mineTab  string

	follows          []dy.User
	followMsg        string
	followLive       []dy.Video
	followLiveSync   syncGate
	followState      map[string]int
	followBusy       map[string]bool
	authorLive       authorLiveState
	shareFriends     []dy.Sharee
	later, laterBusy map[string]bool
	turned, busy     map[string]bool // dyMusic's
	guess            dyGuess
	videoFeedback    map[string]*videoFeedbackState
	feedbackNotice   *videoFeedbackNotice
	unread           int
	rawUnread        int
	notesOpened      bool
	notesReadSynced  bool
	sync             accountSync
	watched          []dy.Video
}

func trade[T any](x, y *T) { *x, *y = *y, *x }

// tradeAccount swaps the account state a holds with s.
func (a *app) tradeAccount(s *dyAccountState) {
	me, signedIn, mine, mineTab := &a.me, &a.signedIn, &a.mine, &a.mineTab
	if a.isTikTok() { // Douyin's are put aside
		if a.dySnap == nil {
			a.dySnap = &platformSnapshot{}
		}
		me, signedIn, mine, mineTab = &a.dySnap.me, &a.dySnap.signedIn, &a.dySnap.mine, &a.dySnap.mineTab
	}
	trade(me, &s.me)
	trade(signedIn, &s.signedIn)
	trade(mine, &s.mine)
	trade(mineTab, &s.mineTab)
	trade(&a.acctGen, &s.gen)
	trade(&a.douyinStarted, &s.started)
	trade(&a.acctBack, &s.back)
	trade(&a.follows, &s.follows)
	trade(&a.followMsg, &s.followMsg)
	trade(&a.followLive, &s.followLive)
	trade(&a.followLiveSync, &s.followLiveSync)
	trade(&a.followState, &s.followState)
	trade(&a.followBusy, &s.followBusy)
	trade(&a.authorLive, &s.authorLive)
	trade(&a.shareFriends, &s.shareFriends)
	trade(&a.later, &s.later)
	trade(&a.laterBusy, &s.laterBusy)
	music := a.dyMusicState()
	trade(&music.turned, &s.turned)
	trade(&music.busy, &s.busy)
	trade(&a.guess, &s.guess)
	trade(&a.videoFeedback, &s.videoFeedback)
	trade(&a.feedbackNotice, &s.feedbackNotice)
	trade(&a.unread, &s.unread)
	trade(&a.rawUnread, &s.rawUnread)
	trade(&a.notesOpened, &s.notesOpened)
	trade(&a.notesReadSynced, &s.notesReadSynced)
	trade(&a.dySync, &s.sync)
	trade(&a.watched, &s.watched)
	trade(&a.dyLanding, &s.landing)
}

// nextAcctGen numbers an account's state, apart from every other's in any window.
func (a *app) nextAcctGen() int {
	h := a.hostApp()
	h.acctSeq++
	return h.acctSeq
}

func (a *app) accts() *dy.Accounts { return &a.hostApp().accounts }

// acctSession is the session of the account in use.
func (a *app) acctSession() string {
	if a.dyUse != nil {
		return a.dyUse.session
	}
	return a.accts().Current
}

// defaultClient is the default account's client, whichever is in use.
func (a *app) defaultClient() *dy.Client {
	if a.dyUse != nil {
		return a.dyDefault
	}
	return a.c
}

// dyWeb is the page the account in use logs in on: for the default one, the
// window's own.
func (a *app) dyWeb() *web {
	if a.dyUse != nil {
		return a.dyUse.page.Load()
	}
	return &a.web
}

// clientWeb is the page a.c writes through.
func (a *app) clientWeb() *web {
	if a.dyUse != nil {
		return a.dyWeb()
	}
	return &a.hostApp().web
}

// openDyPage shows Douyin's page of the account in use, in this window.
func (a *app) openDyPage() error {
	w := a.dyWeb()
	if a.dyUse != nil && w.a != a {
		w.destroy()
		w.a = a
	}
	return w.open(douyinHome)
}

func (h *app) newDyLogin(session string) (*dyLogin, error) {
	c, err := h.defaultClient().ForAccount(session)
	if err != nil {
		return nil, err
	}
	l := &dyLogin{session: session, c: c}
	w := &web{a: h}
	w.session.Store(douyinSession(session))
	l.page.Store(w)
	c.SetWeb(l)
	h.dyLogins = append(h.dyLogins, l)
	return l, nil
}

// dyLoginOf is the login of session, nil for the default account.
func (a *app) dyLoginOf(session string) (*dyLogin, error) {
	h := a.hostApp()
	if session == h.accounts.Current {
		return nil, nil
	}
	if i := slices.IndexFunc(h.dyLogins, func(l *dyLogin) bool { return l.session == session }); i >= 0 {
		return h.dyLogins[i], nil
	}
	return h.newDyLogin(session)
}

// useLogin has a hold l's client and state in place of those in use.
func (a *app) useLogin(l *dyLogin) {
	if l == a.dyUse {
		return
	}
	c := a.dyDefault
	if l != nil {
		c = l.c
	}
	if a.dyUse == nil {
		a.dyDefault = a.c
	}
	s := a.dyAside[l]
	if s == nil {
		s = &dyAccountState{gen: a.nextAcctGen(), signedIn: c.SignedIn(), turned: map[string]bool{}, busy: map[string]bool{}}
	}
	a.tradeAccount(s)
	if a.dyAside == nil {
		a.dyAside = map[*dyLogin]*dyAccountState{}
	}
	delete(a.dyAside, l)
	a.dyAside[a.dyUse] = s
	a.dyUse, a.c = l, c
	a.bindLogin()
}

func (a *app) bindLogin() {
	a.bindDouyin(a.c)
	if a.isTikTok() {
		a.bindTikTok()
	}
}

// withLogin runs fn, on the UI goroutine, with l in use.
func (a *app) withLogin(l *dyLogin, fn func()) {
	prev := a.dyUse
	a.useLogin(l)
	defer a.useLogin(prev)
	fn()
}

// showLogin goes on as l, the account of the Douyin tab now shown, once the
// tab's pages are in place.
func (a *app) showLogin(l *dyLogin) (shown func()) {
	if l == a.dyUse {
		return func() {}
	}
	if a.loginOpen {
		left := a.login
		a.loginOpen, a.dyWeb().layout, a.login = false, false, login{}
		a.loginGen++
		if left.stop != nil { // a verification, let go unpassed
			left.stop()
			a.dyWeb().destroy()
		}
		for _, r := range left.retry {
			if r.cancel != nil {
				r.cancel()
			}
		}
	}
	a.sendWatchedNow()
	a.stopDMWatch()
	a.useLogin(l)
	return func() {
		a.startDouyinServices()
		a.syncDMWatch()
		gen, landing := a.acctGen, a.dyLanding
		a.dyLanding = nil
		for _, fn := range landing {
			a.post(func() { a.landFor(gen, fn) })
		}
	}
}

// accountPost is post for what is asked of Douyin as the account in use: with
// another shown by the time the answer comes, it lands once this one shows
// again, and never if the account is gone.
func (a *app) accountPost() func(func()) {
	if a.isTikTok() {
		return a.post
	}
	gen := a.acctGen
	return func(fn func()) {
		a.post(func() { a.landFor(gen, fn) })
	}
}

// postLogin is accountPost for the end of what made the app acctBusy.
func (a *app) postLogin(gen int, fn func()) {
	a.post(func() {
		a.acctBusy = false
		a.landFor(gen, fn)
	})
}

func (a *app) landFor(gen int, fn func()) {
	if a.acctGen == gen {
		fn()
		return
	}
	for _, s := range a.dyAside {
		if s.gen == gen {
			s.landing = append(s.landing, fn)
		}
	}
}

// switchTabAccount has the tab shown go on as the account of session, and only
// that tab. Without a login there, it asks for one, and the account before
// comes back if that closes without.
func (a *app) switchTabAccount(session string) {
	t, back := a.browserActiveTab(), a.acctSession()
	l, err := a.dyLoginOf(session)
	if err != nil {
		a.toast = "账号没切换：" + err.Error()
		return
	}
	enter := func() {
		a.enterLogin(l)
		a.acctBack = &back
		switch {
		case a.signedIn:
			a.toast = "这个标签页已切换账号"
		case !a.acctBusy:
			a.openLogin()
		}
	}
	if l == nil || l.c.SignedIn() {
		enter()
		return
	}
	a.acctBusy = true
	go func() {
		cs, err := douyinAccountCookies(session)
		if err == nil && dy.LoggedIn(cs) {
			err = l.c.SaveCookies(cs)
		}
		a.post(func() {
			a.acctBusy = false
			switch {
			case err != nil:
				a.toast = "账号没切换：" + err.Error()
			case a.browserActiveTab() == t && a.mode == modeDouyin:
				enter()
			}
		})
	}()
}

// enterLogin has the Douyin tab shown start anew as l.
func (a *app) enterLogin(l *dyLogin) {
	t := a.browserActiveTab()
	a.browserCaptureCurrentIntoTab(t)
	a.browserSuspendTabMedia(t, false)
	a.browserDetachTabSession(t)
	a.browserClearTransientUI()
	t.login, t.customTitle, t.stage, t.forward = l, "", modeMemory{}, nil
	a.browser.switching = true
	a.browserMountTab(t, false)
	a.browser.switching = false
	a.saveSettings()
	a.redraw()
}

// eachDyTab runs fn on every Douyin tab open, and the closed ones that
// 恢复刚关闭的标签页 brings back.
func (a *app) eachDyTab(fn func(w *app, t *browserTab, open bool)) {
	for _, w := range a.allWindows() {
		for i, tabs := range [][]*browserTab{w.browser.tabs, w.browser.closed} {
			for _, t := range tabs {
				if t.kind == browserTabMode && t.mode == modeDouyin {
					fn(w, t, i == 0)
				}
			}
		}
	}
}

// reloadDyTab has t load anew, where it was, as it next shows: its pages read
// as an account it is no longer on.
func (a *app) reloadDyTab(t *browserTab) {
	if t.short == nil {
		return
	}
	saved := a.browserExportSavedTab(t)
	a.browserSuspendTabMedia(t, true)
	t.short, t.lastActiveAt = nil, time.Time{}
	browserSetRestoredContext(a, t, saved.Query, saved.TargetID)
}

// dyTabLogin is the account the open Douyin tabs are on, if they are on one.
func (a *app) dyTabLogin() (l *dyLogin, one bool) {
	seen := false
	one = true
	a.eachDyTab(func(_ *app, t *browserTab, open bool) {
		if open {
			one = one && (!seen || t.login == l)
			l, seen = t.login, true
		}
	})
	return l, seen && one
}

// keepLastAccount makes the account the last Douyin tabs are on the default,
// which the app goes on as with the tabs closed, and starts as.
func (a *app) keepLastAccount() {
	h := a.hostApp()
	if len(h.dyLogins) == 0 || h.acctBusy || a.acctBusy || h.loginOpen || a.loginOpen {
		return
	}
	l := h.dyUse
	if h.browser.on {
		var one bool
		if l, one = h.dyTabLogin(); !one || l == nil || !h.accounts.Saved(l.session) || !l.c.SignedIn() {
			return
		}
	}
	if l != nil && !l.keepFail {
		h.makeDefault(l, func(*dyLogin) {})
	}
}

// makeDefault trades places between l and the default account, then runs done
// with the login of the account that was the default.
func (h *app) makeDefault(l *dyLogin, done func(was *dyLogin)) {
	was, err := h.newDyLogin(h.accounts.Current)
	if err != nil {
		l.keepFail, h.toast = true, "默认账号没保存："+err.Error()
		return
	}
	c := h.defaultClient()
	h.acctBusy = true
	go func() {
		var err error
		if cs := c.CurrentCookies(); dy.LoggedIn(cs) {
			err = was.c.SaveCookies(cs)
		}
		if err == nil {
			err = c.UseLogin(l.c.CurrentCookies())
		}
		h.post(func() {
			h.acctBusy = false
			if err != nil {
				h.dyLogins = slices.DeleteFunc(h.dyLogins, func(o *dyLogin) bool { return o == was })
				l.keepFail, h.toast = true, "默认账号没保存："+err.Error()
				return
			}
			h.accounts.Current = l.session
			h.saveAccounts()
			h.dyLogins = slices.DeleteFunc(h.dyLogins, func(o *dyLogin) bool { return o == l })
			h.web.destroy()
			h.web.session.Store(douyinSession(l.session))
			l.page.Swap(&h.web).destroy()
			h.eachDyTab(func(w *app, t *browserTab, _ bool) {
				switch t.login {
				case l:
					t.login = nil
				case nil:
					w.reloadDyTab(t)
					t.login = was
				}
			})
			for _, w := range h.allWindows() {
				w.tradeDefault(l, was)
			}
			done(was)
			go func() { _ = c.RefreshGuard() }()
		})
	}()
}

// tradeDefault follows makeDefault in one window.
func (a *app) tradeDefault(l, was *dyLogin) {
	c := a.defaultClient()
	aside := map[*dyLogin]*dyAccountState{}
	for o, s := range a.dyAside {
		switch o {
		case l:
			o = nil
		case nil:
			o = was
		}
		aside[o] = s
	}
	a.dyAside = aside
	switch a.dyUse {
	case l:
		a.dyUse, a.c = nil, c
	case nil:
		a.dyUse, a.dyDefault, a.c = was, c, was.c
	}
	a.bindLogin()
	a.web.session.Store(douyinSession(l.session))
}

// dropLogin ends l, whose account is no longer kept: its tabs go on as to.
func (h *app) dropLogin(l, to *dyLogin) {
	h.dyLogins = slices.DeleteFunc(h.dyLogins, func(o *dyLogin) bool { return o == l })
	h.eachDyTab(func(w *app, t *browserTab, open bool) {
		if t.login != l {
			return
		}
		if open && t.id == w.browser.activeID {
			w.enterLogin(to)
			return
		}
		w.reloadDyTab(t)
		t.login = to
	})
	for _, w := range h.allWindows() {
		if w.dyUse == l {
			w.useLogin(to)
		}
		delete(w.dyAside, l)
	}
	l.page.Load().destroy()
	go func() {
		_ = l.c.Logout()
		clearDouyinSession(l.session)
	}()
}

// forgetSession drops the login kept in session, one the account in use has
// taken the place of, or one removed. The default account's place goes to the
// one in use first.
func (a *app) forgetSession(session string) {
	h := a.hostApp()
	if session == h.accounts.Current {
		h.makeDefault(a.dyUse, func(was *dyLogin) { h.dropLogin(was, nil) })
		return
	}
	l, err := a.dyLoginOf(session)
	if err != nil {
		a.toast = "登录状态没读到：" + err.Error()
		return
	}
	h.dropLogin(l, a.dyUse)
}

// tabAccount is the Douyin account t is on, for its tab to tell while the open
// tabs are on more than one.
func (a *app) tabAccount(t *browserTab) (acc dy.Account, ok bool) {
	if t.kind != browserTabMode || t.mode != modeDouyin {
		return acc, false
	}
	if _, one := a.dyTabLogin(); one {
		return acc, false
	}
	accs := a.accts()
	session := accs.Current
	if t.login != nil {
		session = t.login.session
	}
	i := slices.IndexFunc(accs.List, func(o dy.Account) bool { return o.Session == session })
	if i < 0 {
		return acc, false
	}
	return accs.List[i], true
}

func (a *app) browserTabAvatar(c *ui.Context, t *browserTab) {
	if acc, ok := a.tabAccount(t); ok {
		a.avatar(c, pal, acc.Avatar, acc.Name, 16)
	}
}

// savedTabAccount names t's account in settings.json, "" the default one.
func (a *app) savedTabAccount(t *browserTab) string {
	if t.login == nil || t.mode != modeDouyin {
		return ""
	}
	for _, acc := range a.accts().List {
		if acc.Session == t.login.session {
			return acc.SecUID
		}
	}
	return ""
}

func (a *app) restoredTabLogin(secUID string) *dyLogin {
	for _, acc := range a.accts().List {
		if secUID != "" && acc.SecUID == secUID {
			l, err := a.dyLoginOf(acc.Session)
			if err != nil {
				a.toast = "登录状态没读到：" + err.Error()
			}
			return l
		}
	}
	return nil
}
