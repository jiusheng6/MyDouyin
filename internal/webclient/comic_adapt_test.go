package webclient_test

import (
	"encoding/json"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// comicSourcesHarness exercises the real static/comic.js openComicSources view
// across all three source-management adaptations:
// 1. Per-source network routing (global / direct / custom + proxyUrl).
// 2. Cloudflare/web-login guidance & cURL/Cookie import on account-less sources.
// 3. Interactive prompt polling (CAPTCHA input + retry + XSS guard + select + cancel + notices).
const comicSourcesHarness = `
const flat = c => c.flatMap(x => x == null || x === false ? [] : [typeof x === 'object' ? x : { text: String(x) }])
class Elem {
  constructor(tag) {
    Object.assign(this, {
      tag, attrs: {}, listeners: {}, children: [], hidden: false,
      textContent: '', value: '', checked: false, disabled: false,
      open: false, className: '', dataset: {}, parent: null,
    })
    this.classList = {
      toggle: (cls, force) => {
        const set = new Set(this.className.split(/\s+/).filter(Boolean))
        const on = force === undefined ? !set.has(cls) : Boolean(force)
        if (on) set.add(cls)
        else set.delete(cls)
        this.className = [...set].join(' ')
      },
      add: cls => this.classList.toggle(cls, true),
      remove: cls => this.classList.toggle(cls, false),
      contains: cls => this.className.split(/\s+/).includes(cls),
    }
  }
  addEventListener(type, fn, opts) { (this.listeners[type] ||= []).push({ fn, signal: opts?.signal }) }
  emit(type, extra = {}) {
    const ev = { target: this, currentTarget: this, preventDefault() {}, ...extra }
    for (const l of [...(this.listeners[type] || [])]) {
      if (!l.signal?.aborted) l.fn(ev)
    }
  }
  setAttribute(k, v) {
    this.attrs[k] = v
    if (k === 'class') this.className = v
    else if (k === 'value') this.value = String(v)
    else if (k === 'checked') this.checked = true
    else if (k === 'hidden') this.hidden = true
    else if (k === 'open') this.open = true
    else if (k.startsWith('data-')) {
      const prop = k.slice(5).replace(/-([a-z])/g, (_, ch) => ch.toUpperCase())
      this.dataset[prop] = v
    }
  }
  removeAttribute(k) { delete this.attrs[k] }
  append(...c) {
    for (const child of flat(c)) {
      if (child instanceof Elem) child.parent = this
      this.children.push(child)
    }
  }
  replaceChildren(...c) {
    this.children = []
    this.append(...c)
  }
  remove() {
    if (!this.parent) return
    this.parent.children = this.parent.children.filter(c => c !== this)
    this.parent = null
  }
  showModal() { this.open = true; this.attrs.modal = 'true' }
  close() {
    if (!this.open) return
    this.open = false
    this.emit('close')
  }
  focus() { this.focused = true }
  querySelectorAll(sel) {
    const out = []
    const walk = n => {
      for (const c of n.children || []) {
        if (!(c instanceof Elem)) continue
        if (sel === 'details[data-panel]' && c.tag === 'details' && 'panel' in c.dataset) out.push(c)
        walk(c)
      }
    }
    walk(this)
    return out
  }
  get text() {
    if (this.textContent) return this.textContent
    return this.children.map(c => c instanceof Elem ? c.text : c.text).join('')
  }
}

const toasts = []
const toastNode = new Elem('div')
Object.defineProperty(toastNode, 'textContent', {
  get() { return this._tc || '' },
  set(v) { this._tc = String(v); toasts.push(String(v)) },
})
globalThis.document = {
  createElement: tag => new Elem(tag),
  querySelector: sel => sel === '#toast' ? toastNode : null,
  addEventListener() {},
  hidden: false,
}
const store = new Map()
globalThis.localStorage = { getItem: k => store.get(k) ?? null, setItem: (k, v) => store.set(k, String(v)) }
globalThis.location = { hash: '#comic-sources?mode=comic', replace() {} }
globalThis.window = globalThis
globalThis.confirm = () => true

const sources = [
  {
    key: 'cf_only',
    name: 'CF Only',
    enabled: true,
    hasAccount: false,
    siteUrl: 'https://mycomic.com',
    networkMode: 'global',
    proxyUrl: '',
  },
  {
    key: 'evil_url',
    name: 'Evil URL',
    enabled: true,
    hasAccount: false,
    siteUrl: 'javascript:alert(1)',
    networkMode: 'global',
    proxyUrl: '',
  },
  {
    key: 'main_src',
    name: 'Main Source',
    enabled: true,
    hasAccount: true,
    hasAccountLogin: true,
    hasCookieLogin: true,
    webLoginUrl: 'https://www.baozimh.com/user/login',
    siteUrl: 'https://www.baozimh.com',
    networkMode: 'global',
    proxyUrl: '',
    settingsSchema: [
      { key: 'chooseMirror', title: '选择镜像', type: 'callback' },
      { key: 'cancelDemo', title: '取消测试', type: 'callback' },
    ],
  },
]

const requests = []
let pendingPrompts = []
let queuedNotices = []
let resolveLogin = null
let resolveCallback = null
let loginStage = 0

const okJson = (data, status = 200) => ({
  ok: status < 400,
  status,
  headers: { get: () => null },
  json: async () => data,
})

globalThis.fetch = async (url, { method = 'GET', body } = {}) => {
  const parsedBody = body ? JSON.parse(body) : null
  requests.push({ method, url, body: parsedBody })

  if (url === '/api/v1/modes/comic/comic/sources' && method === 'GET') {
    return okJson({ repos: [], sources: sources.map(s => ({ ...s })) })
  }
  if (url === '/api/v1/modes/comic/comic/sources/cf_only' && method === 'PUT') {
    const s = sources.find(x => x.key === 'cf_only')
    if (parsedBody.networkMode === 'custom' && parsedBody.proxyUrl === 'ftp://bad') {
      return okJson({ error: { code: 'bad_request', message: '漫画源网络配置无效' } }, 400)
    }
    s.networkMode = parsedBody.networkMode
    s.proxyUrl = parsedBody.proxyUrl || ''
    return okJson({ ...s })
  }
  if (url === '/api/v1/modes/comic/comic/sources/cf_only/auth' && method === 'POST') {
    return okJson({ ok: true, signedIn: false, message: '过盾验证通过' })
  }
  if (url === '/api/v1/modes/comic/comic/sources/main_src/auth' && method === 'POST') {
    if (parsedBody.action === 'login') {
      loginStage = 1
      pendingPrompts = [{
        id: 'prompt-1',
        sourceKey: 'main_src',
        sourceName: 'Main Source',
        kind: 'input',
        title: '输入图形验证码',
        imageDataUrl: 'data:image/png;base64,iVBORw0KGgo=',
      }]
      return new Promise(resolve => { resolveLogin = resolve })
    }
  }
  if (url === '/api/v1/modes/comic/comic/sources/main_src' && method === 'PUT' && parsedBody?.callbackKey === 'chooseMirror') {
    pendingPrompts = [{
      id: 'prompt-3',
      sourceKey: 'main_src',
      sourceName: 'Main Source',
      kind: 'select',
      title: '选择镜像线路',
      options: ['线路A', '线路B'],
      initialIndex: 1,
    }]
    return new Promise(resolve => { resolveCallback = resolve })
  }
  if (url === '/api/v1/modes/comic/comic/sources/main_src' && method === 'PUT' && parsedBody?.callbackKey === 'cancelDemo') {
    pendingPrompts = [{
      id: 'prompt-4',
      sourceKey: 'main_src',
      sourceName: 'Main Source',
      kind: 'input',
      title: '可取消输入',
    }]
    return new Promise(resolve => { resolveCallback = resolve })
  }
  if (url.startsWith('/api/v1/modes/comic/comic/prompts') && method === 'GET') {
    const drain = url.includes('drain=1')
    const notices = [...queuedNotices]
    if (drain) queuedNotices = []
    return okJson({ prompts: [...pendingPrompts], notices })
  }
  if (url.startsWith('/api/v1/modes/comic/comic/prompts/') && method === 'POST') {
    const id = url.split('/').pop()
    pendingPrompts = pendingPrompts.filter(p => p.id !== id)
    if (id === 'prompt-1') {
      // Wrong captcha triggers a retry prompt with an XSS imageDataUrl to test sanitization.
      loginStage = 2
      pendingPrompts = [{
        id: 'prompt-2',
        sourceKey: 'main_src',
        sourceName: 'Main Source',
        kind: 'input',
        title: '输入图形验证码',
        message: '验证码错误',
        imageDataUrl: 'javascript:alert(1)',
      }]
    } else if (id === 'prompt-2') {
      const s = sources.find(x => x.key === 'main_src')
      s.signedIn = true
      resolveLogin?.(okJson({ ok: true, signedIn: true, message: '登录成功:bob:' + parsedBody.value }))
      resolveLogin = null
    } else if (id === 'prompt-3') {
      queuedNotices.push({ id: 'notice-3', sourceKey: 'main_src', title: '镜像已切换', message: 'index=' + parsedBody.index })
      resolveCallback?.(okJson({ ...sources.find(x => x.key === 'main_src') }))
      resolveCallback = null
    } else if (id === 'prompt-4') {
      resolveCallback?.(okJson({ ...sources.find(x => x.key === 'main_src') }))
      resolveCallback = null
    }
    return okJson({ ok: true })
  }
  return okJson({ error: { message: 'unhandled ' + method + ' ' + url } }, 404)
}

const find = (node, pred) => {
  for (const c of node.children || []) {
    if (!(c instanceof Elem)) continue
    if (pred(c)) return c
    const f = find(c, pred)
    if (f) return f
  }
  return null
}
const findAll = (node, pred, out = []) => {
  for (const c of node.children || []) {
    if (!(c instanceof Elem)) continue
    if (pred(c)) out.push(c)
    findAll(c, pred, out)
  }
  return out
}
const waitFor = async (pred, timeoutMs = 3000) => {
  const deadline = Date.now() + timeoutMs
  while (Date.now() < deadline) {
    const v = pred()
    if (v) return v
    await new Promise(r => setTimeout(r, 20))
  }
  throw new Error('timed out waiting for condition')
}
const settle = (ms = 40) => new Promise(r => setTimeout(r, ms))

const { openComicSources } = await import('./comic.js')
const root = new Elem('main')
const ac = new AbortController()
await openComicSources(root, 'comic', ac.signal)

const sourceCard = key => find(root, n => n.tag === 'article' && n.className.includes('comic-source-item') && n.text.includes(key))

// 1. Network routing on cf_only (which has no settingsSchema).
const cfCard1 = sourceCard('cf_only')
const customBtn = find(cfCard1, n => n.tag === 'button' && n.dataset.netMode === 'custom')
const customForm = find(cfCard1, n => n.tag === 'form' && n.className.includes('comic-net-form'))
const customHiddenInitially = customForm.hidden
customBtn.emit('click')
const customHiddenAfterClick = customForm.hidden
const proxyInput = find(customForm, n => n.tag === 'input')
proxyInput.value = 'http://127.0.0.1:7890'
customForm.emit('submit')
await settle()

// Switch to direct.
const cfCard2 = sourceCard('cf_only')
const directBtn = find(cfCard2, n => n.tag === 'button' && n.dataset.netMode === 'direct')
directBtn.emit('click')
await settle()

// 2. Bypass / Cookie panel on cf_only (hasAccount=false) and evil_url (javascript: blocked).
const cfCard3 = sourceCard('cf_only')
const cfAuthLink = find(cfCard3, n => n.tag === 'a' && n.className.includes('comic-link-btn'))
const evilCard = sourceCard('evil_url')
const evilAuthLink = find(evilCard, n => n.tag === 'a' && n.className.includes('comic-link-btn'))
const cookieForm = find(cfCard3, n => n.tag === 'form' && n.className.includes('comic-cookie-form'))
const cookieArea = find(cookieForm, n => n.tag === 'textarea')
cookieArea.value = "curl 'https://mycomic.com/' -H 'Cookie: cf_clearance=ok' -H 'User-Agent: UA/1'"
cookieForm.emit('submit')
await settle()
const toastAfterCookie = toasts.at(-1)

// 3a. Interactive CAPTCHA login (prompt-1 -> WRONG -> prompt-2 with XSS image blocked -> ABCD).
const mainCard1 = sourceCard('main_src')
const loginForm = find(mainCard1, n => n.tag === 'form' && n.className.includes('comic-inline-form'))
const [userInput, passInput] = findAll(loginForm, n => n.tag === 'input')
userInput.value = 'bob'
passInput.value = 'secret'
loginForm.emit('submit')

const dlg1 = await waitFor(() => find(root, n => n.tag === 'dialog' && n.open))
const dlg1ImgSrc = find(dlg1, n => n.tag === 'img')?.attrs.src || ''
const dlg1Form = find(dlg1, n => n.tag === 'form')
find(dlg1Form, n => n.tag === 'input').value = 'WRONG'
dlg1Form.emit('submit')
const dlg1ClosedImmediately = !dlg1.open

const dlg2 = await waitFor(() => find(root, n => n.tag === 'dialog' && n.open && n !== dlg1))
const dlg2Msg = find(dlg2, n => n.className.includes('comic-prompt-msg'))?.text || ''
const dlg2HasImg = Boolean(find(dlg2, n => n.tag === 'img'))
const dlg2Form = find(dlg2, n => n.tag === 'form')
find(dlg2Form, n => n.tag === 'input').value = 'ABCD'
dlg2Form.emit('submit')
await waitFor(() => toasts.includes('登录成功:bob:ABCD'))
await settle()

// 3b. Interactive callback select dialog + notice toast preserved.
const mainCard2 = sourceCard('main_src')
const cbBtns = findAll(mainCard2, n => n.tag === 'button' && n.text === '执行')
cbBtns[0].emit('click')

const dlg3 = await waitFor(() => find(root, n => n.tag === 'dialog' && n.open))
const optBtns = findAll(dlg3, n => n.tag === 'button' && n.className.includes('comic-prompt-option'))
const optActiveFlags = optBtns.map(b => b.classList.contains('active'))
optBtns[1].emit('click')
await waitFor(() => toasts.includes('镜像已切换: index=1'))
await settle()
const toastAfterCallback = toasts.at(-1)

// 3c. Native Esc / close cancellation sends { cancelled: true }.
const mainCard3 = sourceCard('main_src')
const cbBtns3 = findAll(mainCard3, n => n.tag === 'button' && n.text === '执行')
cbBtns3[1].emit('click')
const dlg4 = await waitFor(() => find(root, n => n.tag === 'dialog' && n.open))
dlg4.close()
await settle()

// 1b. Invalid custom proxy surfaces backend error toast cleanly.
const cfCard4 = sourceCard('cf_only')
find(cfCard4, n => n.tag === 'button' && n.dataset.netMode === 'custom').emit('click')
const badForm = find(cfCard4, n => n.tag === 'form' && n.className.includes('comic-net-form'))
find(badForm, n => n.tag === 'input').value = 'ftp://bad'
badForm.emit('submit')
await settle()
const toastAfterBadProxy = toasts.at(-1)

ac.abort()

console.log(JSON.stringify({
  customHiddenInitially,
  customHiddenAfterClick,
  cfLinkHref: cfAuthLink?.attrs.href || '',
  cfLinkTarget: cfAuthLink?.attrs.target || '',
  cfLinkRel: cfAuthLink?.attrs.rel || '',
  evilHasLink: Boolean(evilAuthLink),
  toastAfterCookie,
  dlg1ImgSrc,
  dlg1ClosedImmediately,
  dlg2Msg,
  dlg2HasImg,
  optActiveFlags,
  toastAfterCallback,
  toastAfterBadProxy,
  putNetBodies: requests.filter(r => r.method === 'PUT' && r.url.endsWith('/cf_only')).map(r => r.body),
  cookieAuthBody: requests.find(r => r.method === 'POST' && r.url.endsWith('/cf_only/auth'))?.body,
  promptReplies: requests.filter(r => r.method === 'POST' && r.url.includes('/comic/prompts/')).map(r => ({
    id: r.url.split('/').pop(),
    body: r.body,
  })),
  drainedAfterCallback: requests.some(r => r.method === 'GET' && r.url.includes('/comic/prompts?drain=1')),
}))
process.exit(0)
`

func TestComicSourcesAdaptUI(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	dir := t.TempDir()
	for _, name := range []string{"comic.js", "ui.js"} {
		b, err := os.ReadFile(filepath.Join("static", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, b := range map[string]string{"package.json": `{"type":"module"}`, "harness.js": comicSourcesHarness} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(b), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.CommandContext(t.Context(), node, "harness.js")
	cmd.Dir = dir
	raw, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, raw)
	}
	var got struct {
		CustomHiddenInitially  bool             `json:"customHiddenInitially"`
		CustomHiddenAfterClick bool             `json:"customHiddenAfterClick"`
		CFLinkHref             string           `json:"cfLinkHref"`
		CFLinkTarget           string           `json:"cfLinkTarget"`
		CFLinkRel              string           `json:"cfLinkRel"`
		EvilHasLink            bool             `json:"evilHasLink"`
		ToastAfterCookie       string           `json:"toastAfterCookie"`
		Dlg1ImgSrc             string           `json:"dlg1ImgSrc"`
		Dlg1ClosedImmediately  bool             `json:"dlg1ClosedImmediately"`
		Dlg2Msg                string           `json:"dlg2Msg"`
		Dlg2HasImg             bool             `json:"dlg2HasImg"`
		OptActiveFlags         []bool           `json:"optActiveFlags"`
		ToastAfterCallback     string           `json:"toastAfterCallback"`
		ToastAfterBadProxy     string           `json:"toastAfterBadProxy"`
		PutNetBodies           []map[string]any `json:"putNetBodies"`
		CookieAuthBody         map[string]any   `json:"cookieAuthBody"`
		PromptReplies          []struct {
			ID   string         `json:"id"`
			Body map[string]any `json:"body"`
		} `json:"promptReplies"`
		DrainedAfterCallback bool `json:"drainedAfterCallback"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	if !got.CustomHiddenInitially || got.CustomHiddenAfterClick {
		t.Fatalf("custom proxy form visibility: initially=%v afterClick=%v", got.CustomHiddenInitially, got.CustomHiddenAfterClick)
	}
	wantNet := []map[string]any{
		{"networkMode": "custom", "proxyUrl": "http://127.0.0.1:7890"},
		{"networkMode": "direct", "proxyUrl": ""},
		{"networkMode": "custom", "proxyUrl": "ftp://bad"},
	}
	if !reflect.DeepEqual(got.PutNetBodies, wantNet) {
		t.Fatalf("PUT network bodies = %+v, want %+v", got.PutNetBodies, wantNet)
	}
	if got.ToastAfterBadProxy != "漫画源网络配置无效" {
		t.Fatalf("toastAfterBadProxy = %q, want 漫画源网络配置无效", got.ToastAfterBadProxy)
	}
	if got.CFLinkHref != "https://mycomic.com/" || got.CFLinkTarget != "_blank" || got.CFLinkRel != "noopener noreferrer" {
		t.Fatalf("cf external link = href:%q target:%q rel:%q", got.CFLinkHref, got.CFLinkTarget, got.CFLinkRel)
	}
	if got.EvilHasLink {
		t.Fatal("javascript: URL must not render an anchor link")
	}
	if got.CookieAuthBody["action"] != "cookie" || got.CookieAuthBody["url"] != "https://mycomic.com" || !strings.HasPrefix(got.CookieAuthBody["cookie"].(string), "curl ") {
		t.Fatalf("cookie auth body = %+v", got.CookieAuthBody)
	}
	if got.ToastAfterCookie != "过盾验证通过" {
		t.Fatalf("toastAfterCookie = %q, want 过盾验证通过", got.ToastAfterCookie)
	}
	if got.Dlg1ImgSrc != "data:image/png;base64,iVBORw0KGgo=" || !got.Dlg1ClosedImmediately {
		t.Fatalf("dlg1: img=%q closed=%v", got.Dlg1ImgSrc, got.Dlg1ClosedImmediately)
	}
	if got.Dlg2Msg != "验证码错误" || got.Dlg2HasImg {
		t.Fatalf("dlg2: msg=%q hasImg=%v (expected XSS image rejected)", got.Dlg2Msg, got.Dlg2HasImg)
	}
	if !reflect.DeepEqual(got.OptActiveFlags, []bool{false, true}) {
		t.Fatalf("select initialIndex highlight = %v, want [false true]", got.OptActiveFlags)
	}
	if got.ToastAfterCallback != "镜像已切换: index=1" || !got.DrainedAfterCallback {
		t.Fatalf("callback notice = %q, drained=%v", got.ToastAfterCallback, got.DrainedAfterCallback)
	}
	if len(got.PromptReplies) != 4 ||
		got.PromptReplies[0].ID != "prompt-1" || got.PromptReplies[0].Body["value"] != "WRONG" ||
		got.PromptReplies[1].ID != "prompt-2" || got.PromptReplies[1].Body["value"] != "ABCD" ||
		got.PromptReplies[2].ID != "prompt-3" || got.PromptReplies[2].Body["index"] != float64(1) ||
		got.PromptReplies[3].ID != "prompt-4" || got.PromptReplies[3].Body["cancelled"] != true {
		t.Fatalf("prompt replies = %+v", got.PromptReplies)
	}
}

// comicFilterHarness exercises the real static/app.js filters() and discover()
// for comic explore (source + tab) and category (source + category + opt0/opt1)
// filter linkage and default option highlighting.
const comicFilterHarness = `
const flat = c => c.flatMap(x => x == null || x === false ? [] : [typeof x === 'object' ? x : { text: String(x) }])
let main
class Elem {
  constructor(tag) {
    Object.assign(this, { tag, attrs: {}, listeners: {}, children: [], className: '', dataset: {}, value: '' })
    this.classList = { toggle() {}, add() {}, remove() {} }
  }
  addEventListener(type, fn) { (this.listeners[type] ||= []).push(fn) }
  setAttribute(k, v) {
    this.attrs[k] = v
    if (k === 'class') this.className = v
    if (k === 'value') this.value = String(v)
  }
  removeAttribute(k) { delete this.attrs[k] }
  append(...c) { this.children.push(...flat(c)) }
  replaceChildren(...c) { this.children = flat(c) }
  replaceWith(n) { if (this === main) main = n }
  remove() {}
  focus() {}
  querySelector(sel) {
    for (const c of this.children) {
      if (!(c instanceof Elem)) continue
      if (sel.startsWith('.') ? c.className.split(' ').includes(sel.slice(1)) : c.tag === sel) return c
      const f = c.querySelector(sel)
      if (f) return f
    }
    return null
  }
  get text() { return this.children.map(c => c instanceof Elem ? c.text : c.text).join('') }
}
main = new Elem('main')
const fixed = new Map(['#platforms', '#scope', '#query', '#suggest', '#theme', '#search', '#toast'].map(id => [id, new Elem(id)]))
globalThis.document = {
  createElement: tag => new Elem(tag),
  querySelector: sel => sel === 'main' ? main : fixed.get(sel),
  querySelectorAll: () => [],
  addEventListener() {},
  documentElement: { dataset: {} },
}
globalThis.matchMedia = () => ({ matches: false })
globalThis.localStorage = { getItem: k => localStorage[k] ?? null, setItem: (k, v) => { localStorage[k] = String(v) } }
const listeners = {}
globalThis.addEventListener = (type, fn) => (listeners[type] ||= []).push(fn)
globalThis.window = globalThis
globalThis.scrollTo = () => {}
globalThis.scrollY = 0
let hash = '#feed?' + new URLSearchParams({ mode: 'comic', channel: 'explore', filter: '' })
globalThis.location = {
  get hash() { return hash },
  set hash(v) { hash = '#' + v.replace(/^#/, ''); setTimeout(() => (listeners.popstate || []).forEach(fn => fn({ state: null }))) },
  replace() {}, reload() {},
}
globalThis.history = { state: null, back() {}, pushState() {} }
const json = data => ({ ok: true, status: 200, headers: { get: () => null }, json: async () => data })
const feedCalls = []

globalThis.fetch = async path => {
  if (path === '/session') return json({ transcode: 'off' })
  if (path === '/api/v1/modes') return json({ modes: [{ id: 'comic', label: '漫画', capabilities: ['comic', 'comic_sources'] }] })
  if (path === '/api/v1/modes/comic/channels') return json({ channels: [{ id: 'explore', title: '发现' }, { id: 'category', title: '分类' }] })
  const q = new URLSearchParams(path.split('?')[1])
  const channel = q.get('channel')
  const filter = q.get('filter') || ''
  feedCalls.push({ channel, filter })
  const fp = new URLSearchParams(filter)
  if (channel === 'explore') {
    const card = { source: 'comic', id: 'main_src::e0', title: 'Explore Item', aspect: '2:3' }
    return json({
      filters: [
        { key: 'source', label: '漫画源', options: [{ value: 'main_src', label: 'Main' }, { value: 'cf_only', label: 'CF' }] },
        { key: 'tab', label: '栏目', options: [{ value: '0', label: '热门' }, { value: '1', label: '最新' }] },
      ],
      shelves: [{ id: 'explore-main_src', title: '热门', items: [card] }],
      items: [card],
    })
  }
  const cat = fp.get('category') || '全部'
  if (cat === '排行榜') {
    return json({
      filters: [
        { key: 'source', label: '漫画源', options: [{ value: 'main_src', label: 'Main' }, { value: 'cf_only', label: 'CF' }] },
        { key: 'category', label: '分类', options: [{ value: '全部', label: '全部' }, { value: '排行榜', label: '排行榜' }] },
        { key: 'opt0', label: '周期', options: [{ value: 'day', label: '日榜' }, { value: 'month', label: '月榜' }] },
      ],
      items: [{ source: 'comic', id: 'main_src::rank', title: 'Rank Item', aspect: '2:3' }],
    })
  }
  return json({
    filters: [
      { key: 'source', label: '漫画源', options: [{ value: 'main_src', label: 'Main' }, { value: 'cf_only', label: 'CF' }] },
      { key: 'category', label: '分类', options: [{ value: '全部', label: '全部' }, { value: '排行榜', label: '排行榜' }] },
      { key: 'opt0', label: '地区', options: [{ value: '', label: '全部' }, { value: 'jp', label: '日漫' }] },
      { key: 'opt1', label: '排序', options: [{ value: '-id', label: '最新' }, { value: 'hot', label: '热门' }] },
    ],
    items: [{ source: 'comic', id: 'main_src::all', title: 'All Item', aspect: '2:3' }],
  })
}

const findAll = (node, pred, out = []) => {
  for (const c of node.children || []) {
    if (!(c instanceof Elem)) continue
    if (pred(c)) out.push(c)
    findAll(c, pred, out)
  }
  return out
}
const settle = () => new Promise(r => setTimeout(r, 25))
const selectedOpts = () => findAll(main, c => c.tag === 'select').map(s => ({
  label: s.attrs['aria-label'],
  value: s.value,
  selectedAttr: s.children.find(o => o.attrs?.selected === '')?.attrs.value ?? null,
}))

await import('./app.js')
await settle()
const exploreInitial = {
  selects: selectedOpts(),
  tileCount: findAll(main, c => c.tag === 'article' && c.className.includes('tile')).length,
}

// Switch to category with populated source/category/opt0/opt1.
location.hash = '#feed?' + new URLSearchParams({
  mode: 'comic',
  channel: 'category',
  filter: 'source=main_src&category=%E5%85%A8%E9%83%A8&opt0=jp&opt1=hot',
})
await settle()
const categoryPopulated = selectedOpts()

// Change category -> must strip opt0 and opt1 while keeping source.
const catSelect = findAll(main, c => c.tag === 'select').find(s => s.attrs['aria-label'] === '分类')
catSelect.value = '排行榜'
catSelect.onchange()
await settle()
const hashAfterCategoryChange = hash
const rankSelects = selectedOpts()

// Populate tab + category + opt0 and change source -> must strip tab, category, and opt*.
location.hash = '#feed?' + new URLSearchParams({
  mode: 'comic',
  channel: 'category',
  filter: 'source=main_src&tab=1&category=%E6%8E%92%E8%A1%8C%E6%A6%9C&opt0=month',
})
await settle()
const srcSelect = findAll(main, c => c.tag === 'select').find(s => s.attrs['aria-label'] === '漫画源')
srcSelect.value = 'cf_only'
srcSelect.onchange()
await settle()
const hashAfterSourceChange = hash

// Empty filter on category -> highlights first default option for every group.
location.hash = '#feed?' + new URLSearchParams({ mode: 'comic', channel: 'category', filter: '' })
await settle()
const categoryDefault = selectedOpts()

console.log(JSON.stringify({
  exploreInitial,
  categoryPopulated,
  hashAfterCategoryChange,
  rankSelects,
  hashAfterSourceChange,
  categoryDefault,
}))
process.exit(0)
`

func TestComicDynamicFiltersLinkage(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	dir := t.TempDir()
	for _, name := range []string{"app.js", "ui.js", "media.js", "player.js", "settings.js", "reader.js", "playback.js", "comic.js", "panda-save.js", "hanime.js", "platforms.js", "tiktok-verify.js"} {
		b, err := os.ReadFile(filepath.Join("static", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, b := range map[string]string{"package.json": `{"type":"module"}`, "harness.js": comicFilterHarness} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(b), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.CommandContext(t.Context(), node, "harness.js")
	cmd.Dir = dir
	raw, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, raw)
	}
	type selState struct {
		Label        string `json:"label"`
		Value        string `json:"value"`
		SelectedAttr string `json:"selectedAttr"`
	}
	var got struct {
		ExploreInitial struct {
			Selects   []selState `json:"selects"`
			TileCount int        `json:"tileCount"`
		} `json:"exploreInitial"`
		CategoryPopulated       []selState `json:"categoryPopulated"`
		HashAfterCategoryChange string     `json:"hashAfterCategoryChange"`
		RankSelects             []selState `json:"rankSelects"`
		HashAfterSourceChange   string     `json:"hashAfterSourceChange"`
		CategoryDefault         []selState `json:"categoryDefault"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	if got.ExploreInitial.TileCount != 1 {
		t.Fatalf("explore tileCount = %d, want 1 (no duplicate shelf+items cards)", got.ExploreInitial.TileCount)
	}
	wantExploreSel := []selState{
		{Label: "漫画源", Value: "main_src", SelectedAttr: "main_src"},
		{Label: "栏目", Value: "0", SelectedAttr: "0"},
	}
	if !reflect.DeepEqual(got.ExploreInitial.Selects, wantExploreSel) {
		t.Fatalf("explore default selects = %+v, want %+v", got.ExploreInitial.Selects, wantExploreSel)
	}
	parseHashFilter := func(rawHash string) url.Values {
		t.Helper()
		_, rawQuery, _ := strings.Cut(rawHash, "?")
		q, err := url.ParseQuery(rawQuery)
		if err != nil {
			t.Fatalf("parse hash query %q: %v", rawHash, err)
		}
		fq, err := url.ParseQuery(q.Get("filter"))
		if err != nil {
			t.Fatalf("parse filter query %q: %v", q.Get("filter"), err)
		}
		return fq
	}

	catFilter := parseHashFilter(got.HashAfterCategoryChange)
	if catFilter.Has("opt0") || catFilter.Has("opt1") || catFilter.Get("source") != "main_src" || catFilter.Get("category") != "排行榜" {
		t.Fatalf("category change filter = %v (hash %q)", catFilter, got.HashAfterCategoryChange)
	}
	wantRankSel := []selState{
		{Label: "漫画源", Value: "main_src", SelectedAttr: "main_src"},
		{Label: "分类", Value: "排行榜", SelectedAttr: "排行榜"},
		{Label: "周期", Value: "day", SelectedAttr: "day"},
	}
	if !reflect.DeepEqual(got.RankSelects, wantRankSel) {
		t.Fatalf("rank selects = %+v, want %+v", got.RankSelects, wantRankSel)
	}
	srcFilter := parseHashFilter(got.HashAfterSourceChange)
	if srcFilter.Has("tab") || srcFilter.Has("category") || srcFilter.Has("opt0") || srcFilter.Get("source") != "cf_only" {
		t.Fatalf("source change filter = %v (hash %q)", srcFilter, got.HashAfterSourceChange)
	}
	wantCatDefault := []selState{
		{Label: "漫画源", Value: "main_src", SelectedAttr: "main_src"},
		{Label: "分类", Value: "全部", SelectedAttr: "全部"},
		{Label: "地区", Value: "", SelectedAttr: ""},
		{Label: "排序", Value: "-id", SelectedAttr: "-id"},
	}
	if !reflect.DeepEqual(got.CategoryDefault, wantCatDefault) {
		t.Fatalf("category default selects = %+v, want %+v", got.CategoryDefault, wantCatDefault)
	}
}
