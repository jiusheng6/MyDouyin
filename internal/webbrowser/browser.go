// Package webbrowser runs the Web service's optional, private browser child.
// The process has only a pipe to the Go adapter. There is no network listener.
package webbrowser

import (
	"bufio"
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
)

//go:embed browser.cjs
var helper string

const (
	blankURL = "https://www.youtube.com/robots.txt"
	maxFrame = 16 << 20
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
}

func New(chrome string) (*Browser, error) {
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
	return &Browser{chrome: chrome, node: node, gate: make(chan struct{}, 1)}, nil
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
	if w := b.worker; w != nil {
		b.worker = nil
		w.close()
	}
}

type request struct {
	URL     string      `json:"url"`
	Script  string      `json:"script"`
	Blank   bool        `json:"blank"`
	Cookies []dy.Cookie `json:"cookies,omitempty"`
}

type response struct {
	Value   json.RawMessage `json:"value"`
	Cookies []dy.Cookie     `json:"cookies"`
	Error   string          `json:"error"`
}

func allowed(page string, blank bool) bool {
	if blank {
		return page == blankURL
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
	if b.idle != nil {
		b.idle.Stop()
	}
	if b.worker == nil {
		w, err := b.start()
		if err != nil {
			return nil, nil, errBrowser
		}
		b.worker = w
	}
	w := b.worker
	done := make(chan response, 1)
	go func() { done <- w.exchange(request{URL: page, Script: script, Blank: blank, Cookies: seeds}) }()
	select {
	case <-ctx.Done():
		b.stopWorker()
		<-done
		return nil, nil, ctx.Err()
	case reply := <-done:
		if reply.Error != "" || !json.Valid(reply.Value) {
			b.stopWorker()
			switch reply.Error {
			case "page":
				return nil, nil, errPage
			case "sandbox":
				return nil, nil, errors.New("服务器 Chromium 沙箱启动失败，请检查容器的非 root 用户和用户命名空间策略")
			case "module":
				return nil, nil, errors.New("服务器未找到 playwright-core，请检查依赖安装和 NODE_PATH")
			}
			return nil, nil, errBrowser
		}
		var next *time.Timer
		next = time.AfterFunc(3*time.Minute, func() {
			b.gate <- struct{}{}
			defer func() { <-b.gate }()
			if b.idle == next {
				b.stopWorker()
			}
		})
		b.idle = next
		return reply.Value, reply.Cookies, nil
	}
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
	if w.in, err = cmd.StdinPipe(); err != nil {
		return nil, err
	}
	r, err := cmd.StdoutPipe()
	if err != nil {
		w.in.Close()
		return nil, err
	}
	w.out = bufio.NewScanner(r)
	w.out.Buffer(nil, maxFrame)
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
		env = append(env, "SystemRoot="+os.Getenv("SystemRoot"), "USERPROFILE="+home, "APPDATA="+home, "LOCALAPPDATA="+home)
	}
	return append(env, "PATH="+strings.Join([]string{filepath.Dir(chrome), "/usr/bin", "/bin"}, string(os.PathListSeparator)))
}

func (w *worker) exchange(r request) response {
	var out response
	if err := json.NewEncoder(w.in).Encode(r); err != nil || !w.out.Scan() || json.Unmarshal(w.out.Bytes(), &out) != nil {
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
