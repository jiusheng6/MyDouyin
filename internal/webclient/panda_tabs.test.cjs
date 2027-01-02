// node --test internal/webclient/panda_tabs.test.cjs
const test = require('node:test')
const assert = require('node:assert/strict')

test('PandaLive keeps its local subscriptions tab, which the server no longer lists as a channel', async t => {
  class Element extends EventTarget {
    children = []
    append(...items) { this.children.push(...items) }
    replaceChildren(...items) { this.children = items }
    setAttribute(k,v) { this[k] = v }
    get options() { return this.children }
    get nodes() { return [this, ...this.children.flatMap(c => c instanceof Element ? c.nodes : [])] }
    querySelector(q) { return this.nodes.find(c => '.' + c.class === q) }
    remove() {}
    focus() {}
  }
  let root
  global.window = Object.assign(new EventTarget(), {scrollTo() {}})
  global.document = {
    documentElement:{dataset:{}}, createElement:() => new Element(), querySelectorAll:() => [],
    querySelector:q => q === 'main' ? {replaceWith(node) { root = node }} : new Element()
  }
  global.history = {}
  global.location = {hash:'#feed?mode=live&channel=rec_pandalive'}
  global.localStorage = {}
  global.matchMedia = () => new EventTarget()
  t.after(() => {
    window.dispatchEvent(new Event('pagehide'))
    for (const key of ['window','document','history','location','localStorage','matchMedia']) delete global[key]
  })
  // liveMode.Channels, without and with the server's PandaLive account.
  const guest = [{id:'live',title:'关注'}, {id:'rec_huya',title:'虎牙'}, {id:'rec_pandalive',title:'PandaLive'}]
  const account = [...guest, {id:'adult_pandalive',title:'PandaLive 19+'}, {id:'following_pandalive',title:'PandaLive 官网关注'}]
  let channels = guest
  const feeds = []
  t.mock.method(global, 'fetch', async path => {
    if (path === '/session') return Response.json({})
    if (path === '/api/v1/modes') return Response.json({modes:[{id:'live',label:'直播'}]})
    const url = new URL(path, 'https://example.org')
    if (url.pathname.endsWith('/channels')) return Response.json({channels})
    feeds.push(url.searchParams.get('channel'))
    return Response.json({items:[]})
  })
  const open = async hash => {
    location.hash = hash
    window.dispatchEvent(new Event('popstate'))
    await new Promise(setImmediate)
  }
  const tabs = () => root.nodes.find(n => n.class === 'tabs').children
  const titles = () => tabs().map(n => n.children[0])
  await import('./static/app.js')
  await new Promise(setImmediate)
  assert.deepEqual(titles(), ['推荐','本地订阅'])
  await open(tabs()[1].href)
  assert.equal(feeds.at(-1), 'pandalive')
  assert.equal(tabs()[1].class, 'active')

  channels = account
  await open('#feed?mode=live&channel=rec_pandalive')
  assert.deepEqual(titles(), ['推荐','仅看 19+','官网关注','本地订阅'])
  await open('#feed?mode=live&channel=live')
  assert.deepEqual(titles(), ['关注','虎牙'])
})
