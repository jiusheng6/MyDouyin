// node --test internal/webclient/hanime.test.cjs
const test = require('node:test')
const assert = require('node:assert/strict')
const routes = import('./static/hanime.js')

const local = 'hanime'
const remote = 'hanime_remote'

test('selects only enabled HAnime1 routes and honors a saved choice', async () => {
  const {hanimeRoute} = await routes
  const both = new Map([[remote, {}], [local, {}], ['other', {}]])
  assert.equal(hanimeRoute(both), local)
  assert.equal(hanimeRoute(both, remote), remote)
  assert.equal(hanimeRoute(both, 'other'), local)
  assert.equal(hanimeRoute(new Set([remote]), local), remote)
  assert.equal(hanimeRoute(new Set(['other']), remote), undefined)
})

test('only passes the positive decimal watch ID to the selected mode', async () => {
  const {hanimeLink} = await routes
  const address = new URL('https://www.hanime1.me/watch?v=123456789012345&utm_source=example#share')
  assert.deepEqual(hanimeLink(address, remote), {mode: remote, id: '123456789012345'})
  assert.equal(hanimeLink(address, 'other'), undefined)
  assert.equal(hanimeLink(address), undefined)
  for (const raw of [
    'https://hanime1.me/watch?v=1234567890123456', 'https://hanime1.me/watch?v=0',
    'https://hanime1.me/watch?v=1a', 'https://hanime1.me/search?v=123',
    'https://hanime1.me.example.org/watch?v=1', 'https://hanime1.me:8888/watch?v=1',
    'https://user@hanime1.me/watch?v=1', 'http://hanime1.me/watch?v=1',
  ]) assert.equal(hanimeLink(new URL(raw), local), undefined, raw)
})

test('offers no links to a disabled route and explains the network in use', async () => {
  const {routeControl} = await routes
  function el(tag, attrs, ...children) {
    return {tag, attrs, children, append(item) { children.push(item) }}
  }
  for (const active of [local, remote]) {
    const requested = []
    const section = routeControl(el, new Set([active]), active, id => {
      requested.push(id)
      return '#feed?mode=' + id
    })
    assert.deepEqual(requested, [active])
    const [nav, hint] = section.children
    assert.match(hint.children[0], active === local ? /服务器/ : /远程/)
    const enabled = nav.children.find(child => child.tag === 'a')
    assert.equal(enabled.attrs['aria-current'], 'page')
    assert.equal(enabled.attrs.href, '#feed?mode=' + active)
    const disabled = nav.children.find(child => child.tag === 'span')
    assert.equal(disabled.attrs['aria-disabled'], 'true')
    assert.equal(disabled.attrs.href, undefined)
  }
})

test('compact scope names leave the route visible on phones', async () => {
  const {hanimeOption} = await routes
  assert.equal(hanimeOption(local, true), 'H1·本地')
  assert.equal(hanimeOption(remote, true), 'H1·远程')
  assert.equal(hanimeOption(remote, false), 'HAnime1 · 远程')
})

test('ranking periods survive route and page changes without leaking into home or catalog', async t => {
  class Element extends EventTarget {
    children = []
    append(...items) { this.children.push(...items) }
    replaceChildren(...items) { this.children = items }
    setAttribute(k,v) { this[k] = v }
    get options() { return this.children }
    get nodes() { return this.removed ? [] : [this, ...this.children.flatMap(c => c instanceof Element ? c.nodes : [])] }
    querySelector(q) { return this.nodes.find(c => '.' + c.class === q) }
    remove() { this.removed = true }
    focus() {}
  }
  let root
  global.window = Object.assign(new EventTarget(), {scrollTo() {}})
  global.document = {
    documentElement:{dataset:{}}, createElement:() => new Element(), querySelectorAll:() => [],
    querySelector:q => q === 'main' ? {replaceWith(node) { root = node }} : new Element()
  }
  global.history = {}
  global.location = {hash:'#feed?mode=hanime'}
  global.localStorage = {}
  global.matchMedia = () => new EventTarget()
  t.after(() => {
    window.dispatchEvent(new Event('pagehide'))
    for (const key of ['window','document','history','location','localStorage','matchMedia']) delete global[key]
  })
  const requests = []
  const periods = [{label:'日榜',value:'本日排行'}, {label:'周榜',value:'本週排行'}, {label:'月榜',value:'本月排行'}]
  t.mock.method(global, 'fetch', async path => {
    if (path === '/session') return Response.json({})
    if (path === '/api/v1/modes') return Response.json({modes:[{id:local}, {id:remote}]})
    const url = new URL(path, 'https://example.org')
    if (url.pathname.endsWith('/channels')) return Response.json({channels:[
      {id:'home', title:'首页'}, {id:'catalog', title:'分类'}, {id:'ranking', title:'榜单'}
    ]})
    const q = url.searchParams
    const source = url.pathname.split('/').at(-2)
    const item = id => ({id, source, title:'作品'+id, badge:'06:00'})
    if (q.get('channel') === 'home') return Response.json({shelves:[{title:'推荐',items:[item('1')]}]})
    if (q.get('channel') === 'catalog') return Response.json({items:[item('4')]})
    const cursor = q.get('cursor')
    requests.push([source, new URLSearchParams(q.get('filter')).get('sort'), cursor])
    return Response.json({filters:[{key:'sort',options:periods}], items:cursor ? [item('3')] : [item('1'),item('2')],
      hasMore:!cursor, nextCursor:'next'})
  })
  const next = () => new Promise(setImmediate)
  const find = label => root.nodes.find(c => c.children.includes(label))
  const enter = async label => {
    location.hash = find(label).href
    window.dispatchEvent(new Event('popstate'))
    await next()
  }
  const ranks = () => root.nodes.filter(n => n.class?.includes('ha-rank')).map(n => n.children[0])
  await import('./static/app.js')
  await next()
  assert.ok(find('推荐') && !find('继续观看') && !find('日榜'))
  await enter('榜单')
  assert.equal(find('日榜')['aria-current'], 'page')
  await enter('周榜')
  await enter('远程')
  assert.equal(find('周榜')['aria-current'], 'page')
  find('加载更多').dispatchEvent(new Event('click'))
  await next()
  assert.deepEqual(ranks(), ['1','2','3'])
  assert.ok(find('06:00'))
  await enter('月榜')
  assert.deepEqual(ranks(), ['1','2'])
  assert.deepEqual(requests, [[local,null,''],[local,'本週排行',''],[remote,'本週排行',''],[remote,'本週排行','next'],[remote,'本月排行','']])
  await enter('分类')
  assert.ok(find('作品4') && !find('日榜'))
  assert.deepEqual(ranks(), [])
})
