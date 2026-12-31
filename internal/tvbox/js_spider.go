package tvbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/eventloop"
	"github.com/MoeForge/moejs/webapi"
	"github.com/andybalholm/cascadia"
	"golang.org/x/net/html"

	"douyin/internal/netproxy"
	"douyin/internal/plugin"
)

const (
	jsMemoryLimit = 64 << 20
	jsMaxModule   = 8 << 20
	jsMaxModules  = 512
	jsMaxStored   = 1 << 20 // what one site may keep in ENV and local
	jsCallTimeout = 30 * time.Second
	jsHostName    = "tvbox-host.js"
)

// jsSpiders runs the type-3 sites that are plain ES modules in this process.
// Their code comes with a subscription and is not trusted: every call has a
// runtime of its own that ends with the call, reads files only for a local
// subscription and only in its folder, and reaches public addresses only.
type jsSpiders struct {
	c      *Client
	public *http.Transport // dials public addresses only

	mu      sync.Mutex
	modules map[string]*moejs.Module     // compiled, until a config loads
	stored  map[string]map[string]string // ENV and local, by site
}

func (c *Client) jsSpiders() *jsSpiders {
	c.jsOnce.Do(func() {
		tr := netproxy.NewTransport(nil)
		// Control sees the address after the lookup, so a name that points
		// at this machine or its network is caught as well.
		tr.DialContext = (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second, Control: jsDialControl}).DialContext
		c.js = &jsSpiders{c: c, public: tr, modules: map[string]*moejs.Module{}, stored: map[string]map[string]string{}}
	})
	return c.js
}

func jsDialControl(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return err
	}
	// 198.18.0.0/15 stays open: proxy apps in TUN mode answer lookups with it.
	if a := ap.Addr().Unmap(); !a.IsGlobalUnicast() || a.IsPrivate() || cgnatPrefix.Contains(a) {
		return errJSPrivateHost
	}
	return nil
}

var errJSPrivateHost = errors.New("tvbox: JS 源不能访问本机或内网地址")

// jsTransport sends the requests of one site's code, each redirect included.
type jsTransport struct {
	js   *jsSpiders
	home string // the site's own host:port when that is on the LAN, else ""
}

func (t jsTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Header.Get("User-Agent") == "" {
		req = req.Clone(req.Context())
		req.Header.Set("User-Agent", t.js.c.ua)
	}
	if isDirectHost(req.URL.Hostname()) {
		if t.home == "" || !strings.EqualFold(req.URL.Host, t.home) {
			if req.Body != nil {
				req.Body.Close()
			}
			return nil, errJSPrivateHost
		}
		return t.js.c.tr.RoundTrip(req)
	}
	if px, err := t.js.c.proxyFor(req); err == nil && px != nil {
		return t.js.c.tr.RoundTrip(req)
	}
	return t.js.public.RoundTrip(req)
}

// forget drops the compiled modules, so that loading a subscription again
// also loads its scripts again.
func (j *jsSpiders) forget() {
	j.mu.Lock()
	clear(j.modules)
	j.mu.Unlock()
}

func (j *jsSpiders) call(ctx context.Context, site Site, method string, fields map[string]string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, jsCallTimeout)
	defer cancel()
	client := &http.Client{Transport: jsTransport{js: j}, CheckRedirect: checkAPIRedirect, Timeout: apiTimeout}
	if u, err := url.Parse(site.API); err == nil && isHTTP(site.API) && isDirectHost(u.Hostname()) {
		client.Transport = jsTransport{js: j, home: u.Host}
	}
	out, err := j.run(ctx, client, site, jsCalls(method, fields))
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		return nil, fmt.Errorf("tvbox: %s 的 JS 源 %s 失败：%w", site.Name, method, err)
	}
	return []byte(out), nil
}

func (j *jsSpiders) run(ctx context.Context, client *http.Client, site Site, calls []jsCall) (string, error) {
	host, err := jsHost()
	if err != nil {
		return "", err
	}
	entry := site.API
	if site.LocalDir != "" && !isHTTP(entry) {
		rel, err := filepath.Rel(site.LocalDir, entry)
		if err != nil {
			return "", err
		}
		entry = (&url.URL{Scheme: "file", Path: "/" + filepath.ToSlash(rel)}).String()
	}
	plugin.WarmSharedIntrinsics()
	rt := moejs.NewRuntime(moejs.Options{
		MemoryLimit:       jsMemoryLimit,
		MutableIntrinsics: true, // scripts written for QuickJS extend String.prototype
		Importer: &moejs.Importer{Resolve: func(ref moejs.Referrer, specifier string) (*moejs.Module, error) {
			return j.resolve(ctx, client, site, ref, specifier)
		}},
	})
	loop, err := eventloop.New(rt, eventloop.Options{})
	if err != nil {
		return "", err
	}
	defer loop.Terminate()
	api, err := webapi.Install(loop, webapi.Options{Client: client, Context: ctx})
	if err != nil {
		return "", err
	}
	defer api.Close()
	defer context.AfterFunc(ctx, func() { loop.Interrupt(ctx.Err()) })()

	headers, _ := json.Marshal(site.Headers)
	plan, _ := json.Marshal(calls)
	var out string
	result := errors.New("脚本没有返回结果")
	// finish ends the loop with the answer: a timer the script left running
	// would keep it going until the deadline.
	finish := func(ok bool) moejs.NativeFunc {
		return func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if out, result = jsArg(args, 0), nil; !ok {
				result = errors.New(out)
			} else if len(out) > maxAPIBytes {
				result = fmt.Errorf("结果超过 %d 字节", maxAPIBytes)
			}
			loop.StopNoWait()
			return moejs.Undefined(), nil
		}
	}
	err = loop.Run(func(rt *moejs.Runtime) error {
		start, err := rt.RunScript(host)
		if err != nil {
			return err
		}
		args := make([]moejs.Value, 0, 9)
		for _, v := range []any{
			finish(true), finish(false), j.store(site), moejs.NativeFunc(jsPdfa), moejs.NativeFunc(jsPdfh),
			entry, site.Ext, string(headers), string(plan),
		} {
			arg, err := rt.FromGo(v)
			if err != nil {
				return err
			}
			args = append(args, arg)
		}
		_, err = rt.CallFunction(start, moejs.Undefined(), args...)
		return err
	})
	if err != nil {
		return "", err
	}
	return out, result
}

// resolve loads the module specifier names in ref's code.
func (j *jsSpiders) resolve(ctx context.Context, client *http.Client, site Site, ref moejs.Referrer, specifier string) (*moejs.Module, error) {
	specifier = strings.TrimSpace(specifier)
	if specifier == "catvod" {
		return jsCatvod()
	}
	u, err := url.Parse(specifier)
	if err != nil {
		return nil, err
	}
	from := ""
	if ref != nil {
		from = ref.Name()
	}
	if base, err := url.Parse(from); err == nil && base.IsAbs() {
		u = base.ResolveReference(u)
	}
	key := u.String()
	switch {
	case u.Scheme == "http" || u.Scheme == "https":
	case u.Scheme == "file" && site.LocalDir != "" && (from == jsHostName || strings.HasPrefix(from, "file:")):
		key = site.LocalDir + "\x00" + key
	default:
		return nil, fmt.Errorf("tvbox: JS 源不能加载模块 %q", specifier)
	}
	j.mu.Lock()
	module := j.modules[key]
	j.mu.Unlock()
	if module != nil {
		return module, nil
	}
	source, err := jsSource(ctx, client, site.LocalDir, u)
	if err != nil {
		return nil, fmt.Errorf("tvbox: 加载 JS 模块 %s 失败：%w", u, err)
	}
	if module, err = moejs.Compile(u.String(), source); err != nil {
		return nil, err
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if loaded := j.modules[key]; loaded != nil {
		return loaded, nil // a module is one per runtime, whoever loads it first
	}
	if len(j.modules) >= jsMaxModules {
		clear(j.modules)
	}
	j.modules[key] = module
	return module, nil
}

func jsSource(ctx context.Context, client *http.Client, dir string, u *url.URL) (string, error) {
	var body io.ReadCloser
	if u.Scheme == "file" {
		// A Root follows neither ".." nor a symbolic link out of dir.
		root, err := os.OpenRoot(dir)
		if err != nil {
			return "", err
		}
		defer root.Close()
		f, err := root.Open(filepath.FromSlash(strings.TrimPrefix(u.Path, "/")))
		if err != nil {
			return "", err
		}
		body = f
	} else {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return "", err
		}
		resp, err := client.Do(req)
		if err != nil {
			return "", err
		}
		body = resp.Body
		if resp.StatusCode != http.StatusOK {
			body.Close()
			return "", newStatusError(resp, req)
		}
	}
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, jsMaxModule+1))
	if err == nil && len(data) > jsMaxModule {
		err = fmt.Errorf("超过 %d 字节", jsMaxModule)
	}
	return string(data), err
}

// store is the (key[, value]) function behind ENV and local. Each site has
// its own values, for as long as the app runs; a null value deletes.
func (j *jsSpiders) store(site Site) moejs.NativeFunc {
	id := site.Key + "\x00" + site.API
	return func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		j.mu.Lock()
		defer j.mu.Unlock()
		key, values := jsArg(args, 0), j.stored[id]
		if len(args) < 2 {
			if v, ok := values[key]; ok {
				return moejs.String(v), nil
			}
			return moejs.Undefined(), nil
		}
		if args[1].IsNullish() {
			delete(values, key)
			return moejs.Undefined(), nil
		}
		value := jsArg(args, 1)
		size := len(key) + len(value)
		for k, v := range values {
			if k != key {
				size += len(k) + len(v)
			}
		}
		if size > jsMaxStored {
			return moejs.Undefined(), fmt.Errorf("保存的数据超过 %d 字节", jsMaxStored)
		}
		if values == nil {
			values = map[string]string{}
			j.stored[id] = values
		}
		values[key] = value
		return moejs.Undefined(), nil
	}
}

func jsArg(args []moejs.Value, i int) string {
	if v := moejs.Arg(args, i); !v.IsNullish() {
		return v.String()
	}
	return ""
}

// jsCall is a method a spider may export, under one of TVBox's two names.
type jsCall struct {
	Name string `json:"name"`
	Args []any  `json:"args"`
}

func jsCalls(method string, fields map[string]string) []jsCall {
	page, _ := strconv.Atoi(fields["pg"])
	page = max(1, page)
	switch method {
	case "homeContent":
		args := []any{fields["filter"] == "true"}
		return []jsCall{{"home", args}, {"homeContent", args}}
	case "homeVideoContent":
		return []jsCall{{"homeVod", nil}, {"homeVideoContent", nil}}
	case "categoryContent":
		extend := map[string]any{}
		_ = json.Unmarshal([]byte(fields["extend"]), &extend)
		args := []any{fields["tid"], page, fields["filter"] == "true", extend}
		return []jsCall{{"category", args}, {"categoryContent", args}}
	case "detailContent":
		return []jsCall{{"detail", []any{fields["id"]}}, {"detailContent", []any{[]string{fields["id"]}}}}
	case "searchContent":
		args := []any{fields["wd"], fields["quick"] == "true", page}
		return []jsCall{{"search", args}, {"searchContent", args}}
	case "playerContent":
		args := []any{fields["flag"], fields["id"]}
		return []jsCall{{"play", args}, {"playerContent", args}}
	}
	return []jsCall{{method, []any{fields[method]}}}
}

// jsPdfa(html, rule) is the outer HTML of every node rule selects.
func jsPdfa(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
	rows := []string{}
	for _, n := range jsSelect(jsArg(args, 0), strings.Split(jsArg(args, 1), "&&")) {
		rows = append(rows, jsOuterHTML(n))
	}
	return r.FromGo(rows)
}

// jsPdfh(html, rule) is the Text, the Html or an attribute of the first node
// rule selects, as its last "&&" part says.
func jsPdfh(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
	parts := strings.Split(jsArg(args, 1), "&&")
	want := "Text"
	if last := len(parts) - 1; last > 0 {
		parts, want = parts[:last], strings.TrimSpace(parts[last])
	}
	nodes := jsSelect(jsArg(args, 0), parts)
	if len(nodes) == 0 {
		return moejs.String(""), nil
	}
	switch want {
	case "Text":
		var b strings.Builder
		for n := range nodes[0].Descendants() {
			if n.Type == html.TextNode {
				b.WriteString(n.Data)
			}
		}
		return moejs.String(strings.Join(strings.Fields(b.String()), " ")), nil
	case "Html":
		return moejs.String(jsOuterHTML(nodes[0])), nil
	}
	for _, a := range nodes[0].Attr {
		if strings.EqualFold(a.Key, want) {
			return moejs.String(a.Val), nil
		}
	}
	return moejs.String(""), nil
}

var jsEqRe = regexp.MustCompile(`:eq\((-?\d+)\)$`)

// jsSelect applies the selectors of a TVBox rule one inside the other. Each
// but the last goes on from its first match, or from the one ":eq(n)" names.
func jsSelect(source string, selectors []string) []*html.Node {
	doc, err := html.Parse(strings.NewReader(source))
	if err != nil {
		return nil
	}
	nodes := []*html.Node{doc}
	for i, sel := range selectors {
		sel = strings.TrimSpace(sel)
		at, one := 0, i < len(selectors)-1
		if m := jsEqRe.FindStringSubmatch(sel); m != nil {
			at, _ = strconv.Atoi(m[1])
			sel, one = strings.TrimSuffix(sel, m[0]), true
		}
		matcher, err := cascadia.Compile(sel)
		if err != nil {
			return nil
		}
		nodes = cascadia.QueryAll(nodes[0], matcher)
		if at < 0 {
			at += len(nodes)
		}
		if len(nodes) == 0 || at < 0 || at >= len(nodes) {
			return nil
		}
		if one {
			nodes = nodes[at : at+1]
		}
	}
	return nodes
}

func jsOuterHTML(n *html.Node) string {
	var b strings.Builder
	_ = html.Render(&b, n)
	return b.String()
}

// jsHost starts a spider: its default export is the spider itself, or a
// function or class that makes one.
var jsHost = sync.OnceValues(func() (*moejs.Script, error) {
	return moejs.CompileScript(jsHostName, `(function (done, fail, store, pdfa, pdfh, entry, ext, siteHeaders, plan) {
  siteHeaders = Object.entries(JSON.parse(siteHeaders) || {});
  const text = v => v == null ? "" : String(v);
  const http = async (url, options) => {
    options = options || {};
    const method = String(options.method || "GET").toUpperCase();
    const headers = new Headers(options.headers || {});
    for (const [name, value] of siteHeaders) if (!headers.has(name)) headers.set(name, value);
    let body = options.body ?? options.data;
    if (body != null && typeof body === "object" && !(body instanceof ArrayBuffer) && !ArrayBuffer.isView(body)) {
      if (options.postType === "json" || text(headers.get("Content-Type")).includes("json")) {
        if (!headers.has("Content-Type")) headers.set("Content-Type", "application/json");
        body = JSON.stringify(body);
      } else {
        body = new URLSearchParams(Object.entries(body).map(([k, v]) => [k, text(v)]));
      }
    }
    const init = {method, headers, signal: AbortSignal.timeout(Number(options.timeout) || 20000)};
    if (method !== "GET" && method !== "HEAD" && body != null) init.body = body;
    const response = await fetch(String(url), init);
    const out = {code: response.status, headers: Object.fromEntries(response.headers.entries())};
    const binary = /octet-stream|protobuf/;
    if (Number(options.buffer) === 2) {
      const bytes = new Uint8Array(await response.arrayBuffer());
      let s = "";
      for (let i = 0; i < bytes.length; i += 8192) s += String.fromCharCode(...bytes.subarray(i, i + 8192));
      out.content = btoa(s);
    } else if (binary.test(out.headers["content-type"]) || binary.test(headers.get("Accept"))) {
      out.content = await response.arrayBuffer();
    } else {
      out.content = await response.text();
    }
    return out;
  };
  const localKey = (a, b) => "local:" + text(a) + (b === undefined ? "" : "\0" + text(b));
  const quiet = () => {};
  Object.assign(globalThis, {
    http, pdfa, pdfh,
    net: {http, getCookie: () => "", setCookie: () => false},
    console: {log: quiet, info: quiet, warn: quiet, error: quiet, debug: quiet},
    ENV: {
      get: (key, fallback) => store("env:" + text(key)) ?? text(fallback),
      set: (key, value) => store("env:" + text(key), text(value)),
      delete: key => store("env:" + text(key), null),
    },
    local: {
      get: (a, b) => store(localKey(a, b)) ?? "",
      set: (a, b, c) => c === undefined ? store(localKey(a), text(b)) : store(localKey(a, b), text(c)),
      delete: (a, b) => store(localKey(a, b), null),
    },
  });
  (async () => {
    let spider = (await import(entry)).default;
    if (typeof spider === "function") {
      spider = /^class[\s{]/.test(Function.prototype.toString.call(spider)) ? new spider() : await spider();
    }
    if (spider == null) throw new Error("模块没有默认导出");
    if (typeof spider.init === "function") await spider.init(ext);
    for (const {name, args} of JSON.parse(plan)) {
      if (typeof spider[name] !== "function") continue;
      const out = await spider[name](...(args || []));
      return typeof out === "string" ? out : JSON.stringify(out ?? {});
    }
    throw new Error("脚本没有这个方法");
  })().then(done, e => fail(text(e?.message || e) + (e?.cause?.message ? "：" + e.cause.message : "")));
})`)
})

// jsCatvod is the module class-style spiders import their base from.
var jsCatvod = sync.OnceValues(func() (*moejs.Module, error) {
	return moejs.Compile("catvod", `export class Spider {}
export const net = {req: (url, options) => globalThis.net.http(url, options)};`)
})
