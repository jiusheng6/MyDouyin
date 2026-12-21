package webclient_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// appHarness opens the real static/app.js on a minimal DOM straight at a
// MyTV 片库 URL whose site fails, as a refresh or a bookmark would, presses
// what the error offers to go back, and prints what each page showed.
const appHarness = `
const flat = c => c.flatMap(x => x == null || x === false ? [] : [typeof x === 'object' ? x : { text: String(x) }])
let main
class Elem {
  constructor(tag) {
    Object.assign(this, { tag, attrs: {}, listeners: {}, children: [], className: '', dataset: {} })
    this.classList = { toggle() {}, add() {}, remove() {} }
  }
  addEventListener(type, fn) { (this.listeners[type] ||= []).push(fn) }
  emit(type) { for (const fn of this.listeners[type] || []) fn({ target: this, preventDefault() {} }) }
  setAttribute(k, v) { this.attrs[k] = v; if (k === 'class') this.className = v }
  removeAttribute(k) { delete this.attrs[k] }
  append(...c) { this.children.push(...flat(c)) }
  replaceChildren(...c) { this.children = flat(c) }
  replaceWith(n) { if (this === main) main = n }
  remove() {}
  focus() {}
  querySelector() { return null }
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
let hash = '#feed?' + new URLSearchParams({ mode: 'tvbox', channel: 'library', filter: 'site=bad' })
globalThis.location = {
  get hash() { return hash },
  set hash(v) { hash = '#' + v.replace(/^#/, ''); setTimeout(() => (listeners.popstate || []).forEach(fn => fn({ state: null }))) },
  replace() {}, reload() {},
}
globalThis.history = { state: null, back() { throw new Error('history.back with no page before this one') }, pushState() {} }
const json = (status, data) => ({ ok: status < 400, status, headers: { get: () => null }, json: async () => data })
const feeds = []
globalThis.fetch = async path => {
  if (path === '/session') return json(200, { transcode: 'off' })
  if (path === '/api/v1/modes') return json(200, { modes: [{ id: 'tvbox', label: '影视' }] })
  if (path === '/api/v1/modes/tvbox/channels') return json(200, { channels: [{ id: 'discover', title: '发现' }, { id: 'library', title: '片库' }] })
  const filter = new URLSearchParams(path.split('?')[1]).get('filter')
  feeds.push(filter)
  if (filter.includes('site=bad')) return json(502, { error: { code: 'site', message: '坏站的T3爬虫homeContent失败' } })
  return json(200, {
    items: [{ source: 'tvbox', id: 'good::42', title: '三体' }],
    filters: [{ key: 'site', label: '站点', options: [{ value: 'good', label: '好站' }, { value: 'bad', label: '坏站' }] }],
  })
}
const settle = () => new Promise(r => setTimeout(r, 20))
const find = (node, pred) => {
  for (const c of node.children || []) {
    if (!(c instanceof Elem)) continue
    if (pred(c)) return c
    const f = find(c, pred)
    if (f) return f
  }
}
const shown = () => ({
  error: find(main, c => c.attrs.role === 'alert')?.children[0].text || '',
  buttons: [...(function* walk(n) { for (const c of n.children) if (c instanceof Elem) { if (c.tag === 'button') yield c.text; yield* walk(c) } })(main)],
  tiles: (function count(n) { return n.children.reduce((k, c) => k + (c instanceof Elem ? (c.tag === 'article') + count(c) : 0), 0) })(main),
  sites: find(main, c => c.tag === 'select')?.children.map(o => o.text) || [],
})
await import('./app.js')
await settle()
const failed = shown()
find(main, c => c.tag === 'button' && c.text === '返回')?.emit('click')
await settle()
console.log(JSON.stringify({ failed, hash, back: shown(), feeds }))
process.exit(0)
`

// A 片库 site that fails to load offers 返回, to 片库 itself, where the
// sites can be picked again, even when the failed page was opened directly
// with nothing before it in history (#1234).
func TestWebLibraryFailureGoesBack1234(t *testing.T) {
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
	for name, b := range map[string]string{"package.json": `{"type":"module"}`, "harness.js": appHarness} {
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
	const want = `{"failed":{"error":"坏站的T3爬虫homeContent失败","buttons":["刷新","返回","重试"],"tiles":0,"sites":[]},` +
		`"hash":"#feed?mode=tvbox&channel=library&filter=",` +
		`"back":{"error":"","buttons":["刷新"],"tiles":1,"sites":["好站","坏站"]},` +
		`"feeds":["site=bad",""]}`
	if got := strings.TrimSpace(string(raw)); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}
