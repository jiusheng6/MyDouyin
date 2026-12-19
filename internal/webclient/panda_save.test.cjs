const test = require('node:test')
const assert = require('node:assert/strict')
const settle = () => new Promise(resolve => setImmediate(resolve))

class Element extends EventTarget {
  classList = {toggle() {}}
  style = {}
  children = []
  setAttribute(key, value) { this[key] = value }
  getAttribute(key) { return this[key] }
  append(...values) { this.children.push(...values) }
  getBoundingClientRect() { return {top:40, bottom:80, right:300} }
  showModal() {}
  remove() {}
  close() { this.dispatchEvent(new Event('close')) }
  click() { if (!this.disabled) this.dispatchEvent(new Event('click')) }
}

test('PandaLive saves are lazy, shared between surfaces, and independent of each other', async t => {
  const {pandaSaveButton} = await import('./static/panda-save.js')
  const session = new AbortController()
  const body = new Element()
  const view = Object.assign(new EventTarget(), {confirm:() => false})
  Object.assign(global, {document:{body,createElement:() => new Element(),documentElement:{clientWidth:390},
    querySelector:() => new Element()}, window:view, innerHeight:720})
  t.after(() => {
    session.abort()
    delete global.document
    delete global.window
    delete global.innerHeight
  })
  const writes = []
  let local = false, guest = true
  t.mock.method(global, 'fetch', async (path, {body}) => {
    assert.equal(path, '/api/v1/play/interact')
    const {id,action,on} = JSON.parse(body)
    assert.equal(id, 'pandalive:host')
    if (action === 'panda_bookmark_status' && guest) return Response.json({error:{code:'need_login'}}, {status:401})
    if (!action.endsWith('_status')) writes.push([action,on])
    if (action === 'follow') local = on
    return Response.json({canFollow:true,followed:action.startsWith('panda_bookmark_') || local})
  })
  const item = {id:'pandalive:host'}
  const card = pandaSaveButton(item,session.signal)
  const player = pandaSaveButton({...item},session.signal)
  assert.equal(fetch.mock.callCount(),0)
  async function open(trigger) {
    trigger.click()
    await settle()
    return body.children.at(-1).children
  }
  let [site,sub] = await open(card)
  assert.equal(site.children.at(-1).textContent,'去登录')
  assert.deepEqual(writes,[])
  sub.click()
  await settle()
  assert.equal(player.textContent,'✓')
  assert.equal(item.extra.pandaLocal,true)
  guest = false
  ;[site,sub] = await open(player)
  assert.equal(site.children.at(-1).textContent,'✓ 已关注')
  assert.equal(sub.children.at(-1).textContent,'✓ 已订阅')
  site.click()
  sub.click()
  assert.deepEqual(writes,[['follow',true]])
  view.confirm = () => true
  sub.click()
  await settle()
  assert.deepEqual(writes,[['follow',true],['follow',false]])
  assert.equal(card.textContent,'✓')
  assert.equal(item.extra.pandaLocal,false)
  assert.equal(item.extra.pandaBookmarked,true)
})
