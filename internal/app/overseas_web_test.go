package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo"

	"douyin/internal/dy"
	"douyin/internal/tiktok"
)

func TestOverseasSessionFallback(t *testing.T) {
	original := newOverseasSession
	defer func() { newOverseasSession = original }()
	attempts := 0
	newOverseasSession = func(mygo.SessionOptions) (*mygo.Session, error) {
		attempts++
		return nil, errors.New("mygo: proxied session conflicts with WEBVIEW2_USER_DATA_FOLDER")
	}
	a := &app{}
	for i, proxy := range []string{"http://127.0.0.1:7890", "http://127.0.0.1:7891"} {
		if err := a.applyProxySetting(proxy); err != nil {
			t.Fatal(err)
		}
		if opts, err := a.overseas.pageOptions(); err != nil || opts.Session != nil {
			t.Fatalf("expected default page session, err=%v", err)
		}
		if s, err := a.overseasCookieSession(); err != nil || s != mygo.DefaultSession() {
			t.Fatalf("expected default cookie session, err=%v", err)
		}
		if attempts != i+1 {
			t.Fatalf("session attempts = %d, want %d", attempts, i+1)
		}
	}
}

type overseasCookieKey struct {
	store mygo.CookiesModule
	site  string
}

func testOverseasCookies(t *testing.T) map[overseasCookieKey]mygo.Cookie {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "APPDATA", "LOCALAPPDATA"} {
		t.Setenv(name, dir)
	}
	// Keep the native store out of the unit test. Use the actual CookiesModule
	// as the key so writing a cookie to the wrong session is observable.
	jar := map[overseasCookieKey]mygo.Cookie{}
	read, set, del := overseasCookies, setOverseasCookie, deleteOverseasCookie
	t.Cleanup(func() { overseasCookies, setOverseasCookie, deleteOverseasCookie = read, set, del })
	overseasCookies = func(s *mygo.Session, site string) ([]mygo.Cookie, error) {
		if c, ok := jar[overseasCookieKey{s.Cookies, site}]; ok {
			return []mygo.Cookie{c}, nil
		}
		return nil, nil
	}
	setOverseasCookie = func(m mygo.CookiesModule, c mygo.Cookie) error {
		jar[overseasCookieKey{m, strings.TrimPrefix(c.Domain, ".")}] = c
		return nil
	}
	deleteOverseasCookie = func(m mygo.CookiesModule, c mygo.Cookie) error {
		delete(jar, overseasCookieKey{m, strings.TrimPrefix(c.Domain, ".")})
		return nil
	}
	return jar
}

func TestOverseasSessionSwitch(t *testing.T) {
	jar := testOverseasCookies(t)
	defer tiktok.SetDefaultCookieProtectorForTest(appTestCookieProtector{key: 42})()
	tt, err := tiktok.New()
	if err != nil {
		t.Fatal(err)
	}
	if err := tt.SaveCookies([]dy.Cookie{{Name: "sessionid", Value: "disk", Domain: ".tiktok.com", Path: "/", HTTPOnly: true}}); err != nil {
		t.Fatal(err)
	}
	ytCookie := mygo.Cookie{Name: "SAPISID", Value: "default", Domain: ".youtube.com", Path: "/"}
	setOverseasCookie(mygo.Cookies, ytCookie)
	a := &app{tt: tt}
	a.ttWeb.a = a
	// An isolated session lets this test run repeatedly in one process. The
	// native WebKit test also exercises the named session and real WebViews.
	proxySession := mygo.NewEphemeralSession()
	a.overseas.session = proxySession
	bridge, err := newWebProxy(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer bridge.close()
	a.overseas.bridge = bridge
	webSignIn := a.ytConfig().WebCookies
	apply := func(raw string, want *mygo.Session) {
		t.Helper()
		if err := a.applyProxySetting(raw); err != nil {
			t.Fatal(err)
		}
		opts, err := a.overseas.pageOptions()
		if err != nil || opts.Session != want {
			t.Fatalf("wrong page session for %q: %v", raw, err)
		}
		up := bridge.upstream.Load()
		if raw == "" && up != nil || raw != "" && (up == nil || up.url.String() != raw) {
			t.Fatal("wrong bridge upstream")
		}
	}
	apply("", nil)
	if webSignIn() != "SAPISID=default" {
		t.Fatal("missing default YouTube login")
	}
	const httpURL = "http://127.0.0.1:7890"
	if err := a.applyProxySetting(httpURL); err != nil {
		t.Fatal(err)
	}
	cs, err := a.ttWeb.Cookies()
	if err != nil || len(cs) != 1 || cs[0].Value != "disk" || !cs[0].HTTPOnly {
		t.Fatal("TikTok restore before first page failed")
	}
	apply(httpURL, proxySession)
	if webSignIn() != "SAPISID=default" {
		t.Fatal("legacy login did not survive switching to a proxy")
	}
	opts, err := a.ytLoginPageOptions()
	if err != nil || opts.Session != proxySession {
		t.Fatal("could not open the explicit YouTube confirmation page")
	}
	a.yt = &ytApp{webAuth: ytWebAuth{flow: &ytWebVerification{session: opts.Session}}}
	if webSignIn() != "SAPISID=default" {
		t.Fatal("empty confirmation page did not inherit the default login")
	}
	ytCookie.Value = "verified"
	setOverseasCookie(proxySession.Cookies, ytCookie)
	if webSignIn() != "SAPISID=verified" || a.rememberYTWebSession(proxySession) != nil {
		t.Fatal("explicit confirmation must use the session shown in the browser")
	}
	a.yt.webAuth.flow = nil
	a.ttWeb.layout, a.ttWeb.login = true, true
	destroyed := false
	a.ytWeb.a = a
	a.ytWeb.v = &ytSigningView{Destroy: func() { destroyed = true }}
	apply("socks5://127.0.0.1:7890", proxySession)
	if !destroyed || a.ytWeb.v != nil {
		t.Fatal("proxy change retained the YouTube signing view")
	}
	if a.ttWeb.layout || a.ttWeb.login || webSignIn() != "SAPISID=verified" {
		t.Fatal("proxy change retained old dialog or lost active sign-in")
	}
	apply("", nil)
	if webSignIn() != "SAPISID=verified" {
		t.Fatal("verification lost on return to system proxy")
	}
	if cs, err := a.ttWeb.Cookies(); err != nil || !tiktok.LoggedIn(cs) {
		t.Fatal("missing TikTok login on default session")
	}
	apply(httpURL, proxySession)
	if err := tt.Logout(); err != nil {
		t.Fatal(err)
	}
	clearOverseasCookies(proxySession, "tiktok.com")
	clearOverseasCookies(proxySession, "youtube.com")
	apply("", nil)
	apply(httpURL, proxySession)
	if len(jar) != 0 || webSignIn() != "" {
		t.Fatal("signed-out cookies resurrected")
	}

	apply("", nil)
	readJar := overseasCookies
	attempts := 0
	overseasCookies = func(s *mygo.Session, site string) ([]mygo.Cookie, error) {
		if s == proxySession {
			attempts++
			return nil, errors.New(`mygo: session "overseas": mygo: proxied session conflicts with WEBVIEW2_USER_DATA_FOLDER`)
		}
		return readJar(s, site)
	}
	if err := a.applyProxySetting(httpURL); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if s, err := a.overseasCookieSession(); err != nil || s != mygo.DefaultSession() {
			t.Fatalf("lazy store failure did not fall back to default session: %v", err)
		}
	}
	if attempts != 1 || bridge.upstream.Load() != nil {
		t.Fatal("failed store was retried or left proxy forwarding enabled")
	}
	overseasCookies = readJar
	apply("http://127.0.0.1:7891", proxySession)
}

func TestOverseasYouTubeSessionRestart(t *testing.T) {
	jar := testOverseasCookies(t)
	dir := t.TempDir()
	proxy := mygo.NewEphemeralSession()
	direct := overseasCookieKey{mygo.DefaultSession().Cookies, "youtube.com"}
	proxied := overseasCookieKey{proxy.Cookies, "youtube.com"}
	cookie := func(value string) mygo.Cookie {
		return mygo.Cookie{Name: "SAPISID", Value: value, Domain: ".youtube.com", Path: "/"}
	}
	start := func(dir string) *app {
		t.Helper()
		a := &app{}
		a.overseas.session = proxy
		if err := a.applyProxySetting("http://127.0.0.1:7890"); err != nil {
			t.Fatal(err)
		}
		// In loadSettings this field becomes available after proxy setup.
		a.settingsFile = filepath.Join(dir, "settings.json")
		return a
	}
	jar[direct] = cookie("legacy")
	a := start(dir)
	if a.ytWebSignIn() != "SAPISID=legacy" {
		t.Fatal("a profile without a source marker should read the default login")
	}
	if _, exists := jar[proxied]; exists {
		t.Fatal("checking the default login populated a second profile")
	}
	jar[proxied] = cookie("confirmed")
	if err := a.rememberYTWebSession(proxy); err != nil || jar[direct].Value != "confirmed" {
		t.Fatalf("failed to mirror the verified session: %v", err)
	}
	if b, err := os.ReadFile(a.ytProxySessionPath()); err != nil || string(b) != "overseas\n" {
		t.Fatalf("the profile should contain only a session selector: %v", err)
	}
	// Mirroring a replacement account may fail. Neither restore the old
	// default account nor erase the new proxy login at startup.
	set := setOverseasCookie
	setOverseasCookie = func(mygo.CookiesModule, mygo.Cookie) error { return errors.New("store unavailable") }
	jar[proxied] = cookie("replacement")
	err := a.rememberYTWebSession(proxy)
	setOverseasCookie = set
	if _, stale := jar[direct]; err == nil || stale || start(dir).ytWebSignIn() != "SAPISID=replacement" {
		t.Fatal("failed mirroring restored the old login or lost the new one")
	}
	// The named WebView renewed its cookie after confirmation. The default
	// store may still have its old cookie, or none at all after a restart.
	jar[direct] = cookie("outdated")
	jar[proxied] = cookie("renewed")
	for range 2 {
		a = start(dir)
		if a.ytWebSignIn() != "SAPISID=renewed" {
			t.Fatal("cold start overwrote the confirmed proxy session")
		}
		delete(jar, direct)
	}
	if err := a.applyProxySetting(""); err != nil || a.ytWebSignIn() != "SAPISID=renewed" || a.ytUsesProxySession() {
		t.Fatalf("handoff to the default session failed: %v", err)
	}
	jar[direct] = cookie("new-default")
	if start(dir).ytWebSignIn() != "SAPISID=new-default" {
		t.Fatal("switching back to the proxy resurrected an old account")
	}
	if err := a.rememberYTWebSession(proxy); err != nil {
		t.Fatal(err)
	}
	if start(t.TempDir()).ytUsesProxySession() {
		t.Fatal("session selector leaked into another profile")
	}
	// On a direct launch the old named profile may not even have been
	// opened. A new default login or logout must take precedence over it.
	jar[direct] = cookie("other-account")
	if err := a.rememberYTWebSession(nil); err != nil || start(dir).ytWebSignIn() != "SAPISID=other-account" {
		t.Fatalf("default confirmation did not replace the old proxy source: %v", err)
	}
	if err := a.rememberYTWebSession(proxy); err != nil {
		t.Fatal(err)
	}
	clearOverseasCookies(nil, "youtube.com")
	if err := a.forgetYTWebSession(); err != nil || start(dir).ytWebSignIn() != "" {
		t.Fatalf("signed-out session was restored: %v", err)
	}
}
