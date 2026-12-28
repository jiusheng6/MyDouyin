package app

import (
	"encoding/json"
	"errors"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"douyin/internal/dy"
	"douyin/internal/tiktok"
)

// The UI thread owns the session, including the first cookie import.
type overseasWeb struct {
	upstream      *url.URL
	bridge        *webProxy
	session       *mygo.Session
	active        bool // TikTok has imported its sign-in into this browser.
	proxyFallback bool
	ytConfirmed   bool // verified in memory, including profiles without a settings file
}

// The named WebView profile can refresh its own cookies after confirmation.
// Remember only which store to trust. Playback consent is checked separately.
func (a *app) ytProxySessionPath() string {
	if dir := a.ytDir(); dir != "" {
		return filepath.Join(dir, "youtube-web-proxy")
	}
	return ""
}

func (a *app) ytUsesProxySession() bool {
	if a.hostApp().overseas.ytConfirmed {
		return true
	}
	if path := a.ytProxySessionPath(); path != "" {
		data, err := readFileWithRetry(path)
		return err == nil && string(data) == "overseas\n"
	}
	return false
}

func (a *app) markYTProxySession() error {
	a.hostApp().overseas.ytConfirmed = true
	if path := a.ytProxySessionPath(); path != "" {
		return writeFileAtomicSynced(path, []byte("overseas\n"), 0o600)
	}
	return nil
}

func (a *app) rememberYTWebSession(s *mygo.Session) error {
	if s == nil || s == mygo.DefaultSession() {
		return a.forgetYTWebSession()
	}
	err := a.markYTProxySession()
	// Keep the default browser usable if the proxy is turned off. A failed
	// copy must not make it authoritative on the next proxied launch.
	return errors.Join(err, copyWebCookies(s, mygo.DefaultSession(), "youtube.com"))
}

func (a *app) forgetYTWebSession() error {
	a.hostApp().overseas.ytConfirmed = false
	if path := a.ytProxySessionPath(); path != "" {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (a *app) changeWebProxy(u *url.URL) {
	o := &a.hostApp().overseas
	a.ttWeb.layout, a.ttWeb.login, a.ttWeb.importOpen = false, false, false
	a.ttWeb.title = ""
	a.ttWeb.destroy()
	a.ytCloseVerify()
	if a.ytWeb.v != nil {
		a.ytWeb.destroy()
	}
	o.upstream = u
	o.proxyFallback = false
	if o.bridge != nil {
		o.bridge.set(u)
	}
	if u == nil && o.active {
		o.active = false
		if err := copyWebCookies(o.session, mygo.DefaultSession(), "tiktok.com"); err != nil {
			log.Printf("tiktok: restore default cookies: %v", err)
		}
	}
	if u == nil && o.session != nil && a.ytUsesProxySession() {
		// An unconfirmed proxy browser must never overwrite a legacy login.
		err := copyWebCookies(o.session, mygo.DefaultSession(), "youtube.com")
		if err == nil {
			err = a.forgetYTWebSession()
		}
		if err != nil {
			log.Print("youtube: keeping confirmed browser after profile handoff failed")
		}
	}
}

var newOverseasSession = mygo.NewSessionWithOptions

// proxyOptions only chooses the browser's network route. In particular,
// opening YouTube's local signing page must not import or remove site data.
func (o *overseasWeb) proxyOptions() (mygo.PageOptions, error) {
	var opts mygo.PageOptions
	if runtime.GOOS == "darwin" {
		opts.UserAgentSuffix = safariUA
	}
	if o.upstream == nil || o.proxyFallback {
		return opts, nil
	}
	// Settings load before App.Run. Start the bridge and touch native cookie
	// stores only when a page or its sign-in cookies are requested.
	if err := o.openProxyStore(); err != nil {
		if o.proxyFallback {
			return opts, nil
		}
		return opts, err
	}
	opts.Session = o.session
	return opts, nil
}

// The confirmed named profile can still be read after a failed handoff
// to the default browser. With no upstream the bridge forwards no traffic.
func (o *overseasWeb) openProxyStore() error {
	if o.session != nil {
		return nil
	}
	if o.proxyFallback {
		return errors.New("overseas web: browser unavailable")
	}
	bridge, err := newWebProxy(o.upstream)
	if err != nil {
		return err
	}
	s, err := newOverseasSession(mygo.SessionOptions{
		Name: "overseas", Proxy: &mygo.SessionProxyConfig{HTTPProxy: bridge.endpoint},
	})
	if err != nil {
		bridge.close()
		o.fallback(err)
		return err
	}
	o.session, o.bridge = s, bridge
	return nil
}

// Only the TikTok browser and its own cookie provider initialize TikTok.
func (o *overseasWeb) pageOptions() (mygo.PageOptions, error) {
	opts, err := o.proxyOptions()
	if err != nil || opts.Session == nil || o.active {
		return opts, err
	}
	if err := copyWebCookies(mygo.DefaultSession(), opts.Session, "tiktok.com"); err != nil {
		if strings.Contains(err.Error(), `mygo: session "overseas":`) {
			o.fallback(err)
			opts.Session = nil
			return opts, nil
		}
		return opts, err
	}
	o.active = true
	return opts, nil
}

// Only an explicit visit to the website can seed a completely new proxy
// browser. An existing profile is shown as-is for the user to confirm.
func (a *app) ytLoginPageOptions() (mygo.PageOptions, error) {
	opts, err := a.hostApp().overseas.proxyOptions()
	if err != nil || opts.Session == nil || a.ytUsesProxySession() {
		return opts, err
	}
	existing, err := overseasCookies(opts.Session, "youtube.com")
	if err != nil || len(existing) != 0 {
		return opts, err
	}
	cs, err := overseasCookies(mygo.DefaultSession(), "youtube.com")
	if err != nil {
		return opts, err
	}
	return opts, writeWebCookies(opts.Session, cs)
}

// A website session is an identity, not a proxy setting. An old build
// saved its confirmed mirror in the default profile. Read that directly
// until the user confirms another profile. HTTP still uses the Go proxy.
func (a *app) ytCookieSession() (*mygo.Session, error) {
	s := mygo.DefaultSession()
	var err error
	selectSession := func() {
		if y := a.yt; y != nil && y.webAuth.flow != nil {
			if chosen := y.webAuth.flow.session; chosen != nil {
				s = chosen
			}
			return
		}
		if !a.ytUsesProxySession() {
			return
		}
		if err = a.hostApp().overseas.openProxyStore(); err != nil {
			return
		}
		s = a.hostApp().overseas.session
	}
	if a.win != nil {
		a.call(selectSession)
	} else {
		selectSession()
	}
	return s, err
}

func (o *overseasWeb) fallback(err error) {
	log.Printf("overseas web: proxy session unavailable, falling back to default session: %v", err)
	o.proxyFallback = true
	if o.bridge != nil {
		// The registered session needs this same endpoint on the next attempt.
		o.bridge.set(nil)
	}
}

// TikTok may restore its account before its first visible page opens.
func (a *app) overseasCookieSession() (*mygo.Session, error) {
	var opts mygo.PageOptions
	var err error
	selectSession := func() { opts, err = a.hostApp().overseas.pageOptions() }
	if a.win != nil {
		a.call(selectSession)
	} else {
		selectSession()
	}
	if opts.Session == nil {
		return mygo.DefaultSession(), err
	}
	return opts.Session, err
}

var (
	overseasCookies      = sessionCookies
	setOverseasCookie    = mygo.CookiesModule.Set
	deleteOverseasCookie = mygo.CookiesModule.Delete
)

func tikTokWebCookies(cs []dy.Cookie) []mygo.Cookie {
	out := make([]mygo.Cookie, 0, len(cs))
	for _, ck := range cs {
		host := strings.TrimPrefix(strings.ToLower(ck.Domain), ".")
		if host != "tiktok.com" && !strings.HasSuffix(host, ".tiktok.com") {
			continue
		}
		var exp time.Time
		if ck.Expires > 0 {
			exp = time.Unix(ck.Expires, 0)
		}
		out = append(out, mygo.Cookie{Name: ck.Name, Value: ck.Value, Domain: ck.Domain, Path: ck.Path,
			Expires: exp, Secure: ck.Secure, HTTPOnly: ck.HTTPOnly})
	}
	return out
}

func writeWebCookies(s *mygo.Session, cs []mygo.Cookie) error {
	if s == nil {
		s = mygo.DefaultSession()
	}
	var first error
	for _, ck := range cs {
		if err := setOverseasCookie(s.Cookies, ck); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func copyWebCookies(src, dst *mygo.Session, site string) error {
	cs, err := overseasCookies(src, site)
	if err != nil {
		return err
	}
	if src == mygo.DefaultSession() && site == "tiktok.com" {
		// A browser import can outlive WebKit. Read the protected TikTok
		// file in memory, with no migration or plaintext copy on disk.
		raw, err := tiktok.ExportPersistedCookiesJSON()
		var saved []dy.Cookie
		if err == nil && json.Unmarshal(raw, &saved) == nil && tiktok.LoggedIn(saved) {
			cs = tikTokWebCookies(saved)
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("tiktok: read saved cookies: %v", err)
		}
	}
	if site == "youtube.com" {
		return syncYTBrowser(dst, cs)
	}
	// A previous run may have logged out while the proxy was off.
	if src == mygo.DefaultSession() {
		if err := clearWebCookies(dst, site); err != nil {
			return err
		}
	}
	return writeWebCookies(dst, cs)
}

// A handoff happens at explicit confirmation or proxy shutdown only.
// WebView2 can leave a cookie visible after Delete. Avoid deleting and
// recreating live entries, and stop on the first failed cleanup.
func syncYTBrowser(dst *mygo.Session, source []mygo.Cookie) error {
	current, err := overseasCookies(dst, "youtube.com")
	if err != nil {
		return err
	}
	type key struct{ domain, path, name string }
	id := func(c mygo.Cookie) key { return key{strings.ToLower(c.Domain), c.Path, c.Name} }
	pending := make(map[key]mygo.Cookie, len(source))
	for _, c := range source {
		pending[id(c)] = c
	}
	for _, c := range current {
		k := id(c)
		if next, ok := pending[k]; ok {
			if c == next {
				delete(pending, k)
			}
			continue
		}
		if err := deleteOverseasCookie(dst.Cookies, c); err != nil {
			return err
		}
	}
	for _, c := range pending {
		if err := setOverseasCookie(dst.Cookies, c); err != nil {
			// Don't leave the previous account's version of a failed key.
			for _, old := range current {
				if id(old) == id(c) && old.Value != c.Value {
					return errors.Join(err, deleteOverseasCookie(dst.Cookies, old))
				}
			}
			return err
		}
	}
	return nil
}

func clearWebCookies(s *mygo.Session, site string) error {
	list, err := overseasCookies(s, site)
	if err != nil {
		return err
	}
	var first error
	for _, ck := range list {
		if err := deleteOverseasCookie(s.Cookies, ck); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func clearOverseasCookies(proxySession *mygo.Session, site string) {
	for _, s := range []*mygo.Session{proxySession, mygo.DefaultSession()} {
		if s != nil {
			if err := clearWebCookies(s, site); err != nil {
				log.Printf("%s: clear web cookies: %v", site, err)
			}
		}
	}
}
