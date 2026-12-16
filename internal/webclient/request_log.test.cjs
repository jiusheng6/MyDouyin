// node --test internal/webclient/request_log.test.cjs
const test = require('node:test')
const assert = require('node:assert/strict')
const ui = import('./static/settings.js')

class Element extends EventTarget {
  constructor(tag) { super(); this.tag = tag }
  children = []
  setAttribute(key, value) { this[key] = value }
  append(...items) { this.children.push(...items) }
  replaceChildren(...items) { this.children = items }
  set textContent(value) { this.replaceChildren(value) }
  get textContent() { return this.children.map(c => c instanceof Element ? c.textContent : c).join('') }
  find(tag) {
    if (this.tag === tag) return this
    for (const child of this.children) {
      if (!(child instanceof Element)) continue
      const found = child.find(tag)
      if (found) return found
    }
  }
}

async function open(t, respond) {
  const scope = new AbortController()
  const root = new Element('main')
  global.document = { createElement: tag => new Element(tag) }
  t.after(() => { scope.abort(); delete global.document })
  const fetch = t.mock.method(global, 'fetch', respond)
  await (await ui).settings(root, [], scope.signal, 'requests')
  const [url, opts] = fetch.mock.calls[0].arguments
  assert.equal(url, '/api/v1/diagnostics/requests')
  assert.equal(opts.cache, 'no-store')
  assert.equal(opts.signal, scope.signal)
  return { root, scope, fetch, refresh: root.find('button'), filter: root.find('select'), list: root.find('ol') }
}

const latest = {
  time: '2026-12-16T11:52:41.123Z', method: 'GET', route: 'tiktok.following_users', status: 502,
  durationMs: 123, upstreamStatus: 200, pageReady: true, signatureSeen: false, code: 'tiktok_empty_response',
  body: 'sensitive', query: 'sensitive',
}

test('renders sanitized diagnostics in server order and filters without additional requests', async t => {
  const items = [latest,
    { time: '2026-12-16T11:52:40Z', method: 'GET', route: 'youtube.comments', status: 200, durationMs: 0 },
    { time: '2026-12-16T11:52:39Z', method: 'GET', route: 'tiktok.following', status: 200, durationMs: 27 }]
  const { root, list, filter, fetch } = await open(t, () => Response.json({ items, capacity: 100 }))
  assert.doesNotMatch(root.textContent, /sensitive/)
  assert.match(list.children[0].textContent, /TikTok · 关注列表 GET.*本站 HTTP 502.*123 ms.*上游 HTTP 200.*空响应.*页面已就绪.*未观察到签名参数/)
  assert.match(list.children[1].textContent, /YouTube · 评论.*0 ms/)
  filter.value = 'tiktok'
  filter.dispatchEvent(new Event('change'))
  assert.equal(list.children.length, 2)
  assert.match(list.children[1].textContent, /关注作品/)
  filter.value = 'error'
  filter.dispatchEvent(new Event('change'))
  assert.equal(list.children.length, 1)
  assert.equal(fetch.mock.callCount(), 1)
})

test('unsupported and unprotected servers hide controls and omit server error text', async t => {
  for (const status of [403, 404]) await t.test(String(status), async t => {
    const { root, refresh, filter } = await open(t, () => Response.json({ error: { message: 'sensitive' } }, { status }))
    assert.match(root.textContent, status === 403 ? /站点密码/ : /不支持/)
    assert.doesNotMatch(root.textContent, /sensitive/)
    assert.ok(refresh.hidden && filter.hidden)
  })
})

test('displays fixed reasons and distinguishes zero items from unavailable counts', async t => {
  const items = [{ ...latest, reason: 'list_missing' },
    { ...latest, status: 409, code: 'tiktok_browser_login', reason: 'sensitive' },
    { ...latest, status: 200, code: '', itemCount: 0 },
    { ...latest, status: 200, code: '', itemCount: 17 }]
  const { list } = await open(t, () => Response.json({ items }))
  assert.match(list.children[0].textContent, /已核对账号.*关注名单/)
  assert.match(list.children[1].textContent, /登录.*授权已保留/)
  assert.doesNotMatch(list.children[1].textContent, /sensitive|返回 0 条/)
  assert.match(list.children[2].textContent, /返回 0 条/)
  assert.match(list.children[3].textContent, /返回 17 条/)
})

test('manual refresh recovers from transient errors and ignores late results after navigation', async t => {
  const { root, refresh, scope, list, fetch } = await open(t, () => new Response('', { status: 503 }))
  assert.match(root.textContent, /稍后刷新/)
  fetch.mock.mockImplementationOnce(() => Response.json({ items: [] }))
  refresh.dispatchEvent(new Event('click'))
  await new Promise(setImmediate)
  assert.match(root.textContent, /暂无记录/)
  fetch.mock.mockImplementationOnce(() => Response.json({ items: [latest] }))
  refresh.dispatchEvent(new Event('click'))
  refresh.dispatchEvent(new Event('click'))
  scope.abort()
  await new Promise(setImmediate)
  assert.equal(fetch.mock.callCount(), 3)
  assert.equal(list.children.length, 0)
})
