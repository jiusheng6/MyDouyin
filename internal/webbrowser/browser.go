// Package webbrowser runs the Web service's optional, private browser child.
// The process has only a pipe to the Go adapter. There is no network listener.
package webbrowser

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"douyin/internal/dy"
	"douyin/internal/tiktok"
)

//go:embed browser.cjs
var helper string

const (
	blankURL     = "https://www.youtube.com/robots.txt"
	followingURL = "https://www.tiktok.com/following"
	maxFrame     = 16 << 20
)

var (
	errBrowser = errors.New("服务器浏览器不可用，请运行 --check-browser 检查 Chromium、Node 和沙箱")
	errPage    = errors.New("服务器浏览器无法加载或运行平台页面，请检查网络或平台验证要求")
	errTarget  = errors.New("不支持的服务器浏览器页面")
)

// Browser serializes changes to each platform's page. The Chrome process
// is started lazily, shared by both isolated pages and reclaimed on idle.
type Browser struct {
	chrome, node string
	gate         chan struct{}
	worker       *worker
	closed       bool
	idle         *time.Timer
	store        *tiktok.WebCookieStore
	verification verifyLease
}

func New(chrome string) (*Browser, error) {
	return NewWithStore(chrome, nil)
}

// NewWithStore keeps keys, persistent files and the gateway session out of
// the browser child. A nil store retains the stateless guest behavior.
func NewWithStore(chrome string, store *tiktok.WebCookieStore) (*Browser, error) {
	if !filepath.IsAbs(chrome) {
		return nil, errors.New("MYDOUYIN_WEB_CHROMIUM 必须是绝对路径")
	}
	if _, err := exec.LookPath(chrome); err != nil {
		return nil, errBrowser
	}
	node, err := exec.LookPath("node")
	if err != nil {
		return nil, errBrowser
	}
	return &Browser{chrome: chrome, node: node, gate: make(chan struct{}, 1), store: store}, nil
}

// Check runs a local, synthetic document without contacting a platform.
func (b *Browser) Check(ctx context.Context) error {
	value, _, err := b.Eval(ctx, blankURL, "Promise.resolve(JSON.stringify(location.origin))", true, nil)
	if err != nil {
		return err
	}
	var origin string
	if json.Unmarshal(value, &origin) != nil || origin != "https://www.youtube.com" {
		return errBrowser
	}
	return nil
}

func (b *Browser) Close() {
	b.gate <- struct{}{}
	defer func() { <-b.gate }()
	b.closed = true
	if b.idle != nil {
		b.idle.Stop()
	}
	b.stopWorker()
}

func (b *Browser) stopWorker() {
	b.verification = verifyLease{}
	if w := b.worker; w != nil {
		b.worker = nil
		w.close()
	}
}

type request struct {
	URL     string                `json:"url"`
	Script  string                `json:"script"`
	Blank   bool                  `json:"blank"`
	Cookies []dy.Cookie           `json:"cookies,omitempty"`
	Scope   string                `json:"scope,omitempty"`
	Origins json.RawMessage       `json:"origins,omitempty"`
	Verify  *tiktok.VerifyRequest `json:"verify,omitempty"`
}

type response struct {
	Value   json.RawMessage `json:"value"`
	Cookies []dy.Cookie     `json:"cookies"`
	Error   string          `json:"error"`
	Origins json.RawMessage `json:"origins"`
}

func allowed(page string, blank bool) bool {
	if blank {
		return page == blankURL
	}
	if page == followingURL {
		return true
	}
	u, err := url.Parse(page)
	if err != nil || u.Scheme != "https" || u.Host != "www.tiktok.com" || u.User != nil || u.RawPath != "" {
		return false
	}
	switch u.Path {
	case "/", "/live", "/explore", "/foryou":
		return true
	}
	return false
}

func (b *Browser) Eval(ctx context.Context, page, script string, blank bool, seeds []dy.Cookie) (json.RawMessage, []dy.Cookie, error) {
	if !allowed(page, blank) || (blank && len(seeds) > 0) {
		return nil, nil, errTarget
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	select {
	case b.gate <- struct{}{}:
		defer func() { <-b.gate }()
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	}
	if b.closed {
		return nil, nil, errBrowser
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	r := request{URL: page, Script: script, Blank: blank, Cookies: seeds}
	if page == followingURL && (b.store == nil || !tiktok.LoggedIn(seeds)) {
		return nil, nil, tiktok.ErrNeedLogin
	}
	if !blank && b.store != nil {
		scope, err := b.store.BrowserScope(seeds)
		if err != nil {
			return nil, nil, tiktok.ErrCookieStore
		}
		r.Scope = scope
		if page == followingURL && scope == "" {
			return nil, nil, tiktok.ErrNeedLogin
		}
		b.expireVerification(scope)
		if b.verification.token != "" {
			return nil, nil, tiktok.ErrVerificationBusy
		}
	}
	reply, err := b.exchangeLocked(ctx, r)
	return reply.Value, reply.Cookies, err
}

// exchangeLocked is shared by ordinary platform calls and manual gestures.
// Only the Go parent can restore or checkpoint an authenticated origin.
func (b *Browser) exchangeLocked(ctx context.Context, r request) (response, error) {
	if b.worker == nil {
		w, err := b.start()
		if err != nil {
			return response{}, errBrowser
		}
		b.worker = w
	}
	if b.idle != nil {
		b.idle.Stop()
	}
	defer b.scheduleIdle()
	w := b.worker
	if r.Scope != "" {
		// A damaged snapshot must never prevent using the existing grant.
		r.Origins, _ = b.store.BrowserOrigins(r.Scope)
	}
	done := make(chan response, 1)
	go func() { done <- w.exchange(r) }()
	select {
	case <-ctx.Done():
		b.stopWorker()
		<-done
		return response{}, ctx.Err()
	case reply := <-done:
		if reply.Error != "" || !json.Valid(reply.Value) {
			b.stopWorker()
			switch reply.Error {
			case "page":
				return response{}, errPage
			case "sandbox":
				return response{}, errors.New("服务器 Chromium 沙箱启动失败，请检查容器的非 root 用户和用户命名空间策略")
			case "module":
				return response{}, errors.New("服务器未找到 playwright-core，请检查依赖安装和 NODE_PATH")
			}
			return response{}, errBrowser
		}
		if r.Scope != "" && !bytes.Equal(r.Origins, reply.Origins) && tiktok.LoggedIn(reply.Cookies) && hasBrowserData(reply.Origins) {
			// A guest, an expired account, or an in-flight switch must never
			// write data into a different profile.
			if scope, err := b.store.BrowserScope(reply.Cookies); err == nil && scope == r.Scope {
				if err := b.store.SaveBrowserOrigins(scope, reply.Origins); err != nil && r.Verify != nil && r.Verify.Action == "finish" {
					return response{}, tiktok.ErrCookieStore
				}
			}
		}
		return reply, nil
	}
}

// Absence of storage in a browser reply is not an instruction to clear the
// saved profile. Only a login change or logout should remove that snapshot.
func hasBrowserData(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var sites []struct {
		LocalStorage []json.RawMessage `json:"localStorage"`
		IndexedDB    []json.RawMessage `json:"indexedDB"`
	}
	return json.Unmarshal(raw, &sites) == nil && len(sites) == 1 &&
		(len(sites[0].LocalStorage) != 0 || len(sites[0].IndexedDB) != 0)
}

func (b *Browser) scheduleIdle() {
	if b.worker == nil {
		return
	}
	if b.idle != nil {
		b.idle.Stop()
	}
	wait := 3 * time.Minute
	if left := time.Until(b.verification.until); left > wait {
		wait = left
	}
	var next *time.Timer
	next = time.AfterFunc(wait, func() {
		b.gate <- struct{}{}
		defer func() { <-b.gate }()
		if b.idle == next {
			b.stopWorker()
		}
	})
	b.idle = next
}

type worker struct {
	cmd  *exec.Cmd
	home string
	in   io.WriteCloser
	out  *bufio.Scanner
}

func (b *Browser) start() (*worker, error) {
	home, err := os.MkdirTemp("", "mydouyin-browser-")
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(b.node, "-e", helper)
	cmd.Dir = home
	cmd.Env = childEnv(home, b.chrome)
	w := &worker{cmd: cmd, home: home}
	defer func() {
		if cmd.Process == nil {
			os.RemoveAll(home)
		}
	}()
	if runtime.GOOS == "windows" {
		// Chromium resolves the default profile relative to these known
		// folders even when Playwright supplies a separate user-data-dir.
		for _, name := range []string{"Local", "Roaming"} {
			if err := os.MkdirAll(filepath.Join(home, "AppData", name), 0700); err != nil {
				return nil, err
			}
		}
	}
	if w.in, err = cmd.StdinPipe(); err != nil {
		return nil, err
	}
	r, err := cmd.StdoutPipe()
	if err != nil {
		w.in.Close()
		return nil, err
	}
	w.out = bufio.NewScanner(r)
	// Allow for an encrypted-on-save origin snapshot in addition to the
	// normal adapter reply. The two values are validated independently.
	w.out.Buffer(nil, maxFrame+(6<<20))
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	return w, nil
}

// Never inherit the Web password, session keys, proxy credentials or the
// server's /data profile. Resolve the dependency only from an explicit path.
func childEnv(home, chrome string) []string {
	modules := os.Getenv("NODE_PATH")
	if modules == "" {
		modules = "/opt/mydouyin/node_modules"
	}
	env := []string{
		"HOME=" + home, "TMPDIR=" + home, "TMP=" + home, "TEMP=" + home,
		"NODE_PATH=" + modules, "CHROME=" + chrome, "LANG=C.UTF-8",
	}
	if runtime.GOOS == "windows" {
		env = append(env, "SystemRoot="+os.Getenv("SystemRoot"), "USERPROFILE="+home,
			"APPDATA="+filepath.Join(home, "AppData", "Roaming"), "LOCALAPPDATA="+filepath.Join(home, "AppData", "Local"))
	}
	return append(env, "PATH="+strings.Join([]string{filepath.Dir(chrome), "/usr/bin", "/bin"}, string(os.PathListSeparator)))
}

func (w *worker) exchange(r request) response {
	var out response
	enc := json.NewEncoder(w.in)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(r); err != nil || !w.out.Scan() || json.Unmarshal(w.out.Bytes(), &out) != nil {
		return response{Error: "browser"}
	}
	return out
}

func (w *worker) close() {
	w.in.Close()
	timeout := time.AfterFunc(2500*time.Millisecond, func() { w.cmd.Process.Kill() })
	_ = w.cmd.Wait()
	timeout.Stop()
	_ = os.RemoveAll(w.home)
}
