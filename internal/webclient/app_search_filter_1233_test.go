package webclient_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// searchFilterHarness runs the real static/app.js on #search?mode=tvbox,
// verifies the 站点 filter dropdown renders from section.filters, switches to a
// specific site (including one with 0 hits where the dropdown must stay usable),
// and switches back to 全部站点 to clear the filter.
const searchFilterHarness = `
const flat = c => c.flatMap(x => x == null || x === false ? [] : [typeof x === 'object' ? x : { text: String(x) }])
let main
class Elem {
  constructor(tag) {
    Object.assign(this, { tag, attrs: {}, listeners: {}, children: [], className: '', dataset: {}, value: '' })
    this.classList = { toggle() {}, add() {}, remove() {} }
  }
  addEventListener(type, fn) { (this.listeners[type] ||= []).push(fn) }
  emit(type) { for (const fn of this.listeners[type] || []) fn({ target: this, preventDefault() {} }) }
  setAttribute(k, v) { this.attrs[k] = v; if (k === 'class') this.className = v; if (k === 'value') this.value = v }
  removeAttribute(k) { delete this.attrs[k] }
  append(...c) { this.children.push(...flat(c)) }
  replaceChildren(...c) { this.children = flat(c) }
  replaceWith(n) { if (this === main) main = n }
  remove() {}
  focus() {}
  querySelector(sel) {
    if (sel === '.tile') return find(this, c => c.className.split(' ').includes('tile')) || null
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
let hash = '#search?' + new URLSearchParams({ mode: 'tvbox', q: '三体' })
globalThis.location = {
  get hash() { return hash },
  set hash(v) { hash = '#' + v.replace(/^#/, ''); setTimeout(() => (listeners.popstate || []).forEach(fn => fn({ state: null }))) },
  replace() {}, reload() {},
}
globalThis.history = { state: null, back() {}, pushState() {} }
const json = (status, data) => ({ ok: status < 400, status, headers: { get: () => null }, json: async () => data })
const calls = []
const filterGroups = [{
  key: 'site',
  label: '站点',
  options: [
    { value: '', label: '全部站点' },
    { value: 'fm', label: '肥猫（当前）' },
    { value: 'empty', label: '空站' },
  ],
}]
globalThis.fetch = async path => {
  if (path === '/session') return json(200, { transcode: 'off' })
  if (path === '/api/v1/modes') return json(200, { modes: [{ id: 'tvbox', label: '影视' }] })
  const qs = new URLSearchParams(path.split('?')[1])
  const filter = qs.get('filter') || ''
  calls.push(filter)
  if (filter === 'site=empty') {
    return json(200, { sections: [{ source: 'tvbox', label: '影视', items: [], filters: filterGroups }] })
  }
  return json(200, {
    sections: [{
      source: 'tvbox',
      label: '影视',
      items: [{ source: 'tvbox', id: 'fm::1', title: '三体', author: '肥猫' }],
      filters: filterGroups,
    }],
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
const snap = () => {
  const sel = find(main, c => c.tag === 'select')
  return {
    hash,
    selected: sel ? sel.value : null,
    options: sel ? sel.children.map(o => o.text) : [],
    tiles: (function count(n) { return n.children.reduce((k, c) => k + (c instanceof Elem ? (c.tag === 'article') + count(c) : 0), 0) })(main),
  }
}
await import('./app.js')
await settle()
const initial = snap()

// Pick a site with 0 hits: dropdown must stay visible and selected.
const sel1 = find(main, c => c.tag === 'select')
sel1.value = 'empty'
sel1.onchange()
await settle()
const filteredEmpty = snap()

// Switch back to 全部站点: clears filter param and restores aggregated hits.
const sel2 = find(main, c => c.tag === 'select')
sel2.value = ''
sel2.onchange()
await settle()
const backToAll = snap()

console.log(JSON.stringify({ calls, initial, filteredEmpty, backToAll }))
process.exit(0)
`

func TestWebSearchRendersTVBoxSiteFilter1233(t *testing.T) {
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
	for name, b := range map[string]string{"package.json": `{"type":"module"}`, "harness.js": searchFilterHarness} {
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
	const want = `{"calls":["","site=empty",""],` +
		`"initial":{"hash":"#search?mode=tvbox&q=%E4%B8%89%E4%BD%93","selected":"","options":["全部站点","肥猫（当前）","空站"],"tiles":1},` +
		`"filteredEmpty":{"hash":"#search?mode=tvbox&q=%E4%B8%89%E4%BD%93&filter=site%3Dempty","selected":"empty","options":["全部站点","肥猫（当前）","空站"],"tiles":0},` +
		`"backToAll":{"hash":"#search?mode=tvbox&q=%E4%B8%89%E4%BD%93","selected":"","options":["全部站点","肥猫（当前）","空站"],"tiles":1}}`
	if got := strings.TrimSpace(string(raw)); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}
