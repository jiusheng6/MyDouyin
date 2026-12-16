// node --test internal/webclient/tiktok_verify.test.cjs
const test = require('node:test')
const assert = require('node:assert/strict')
const ui = import('./static/tiktok-verify.js')
const next = () => new Promise(setImmediate)
const lease = 'a'.repeat(64)
const challenge = { lease, state: 'challenge', frame: 'b'.repeat(32), image: 'data:image/jpeg;base64,AA==' }

class Element extends EventTarget {
  children = []
  append(...items) { this.children.push(...items) }
  replaceChildren(...items) { this.children = items }
  set textContent(value) { this.replaceChildren(value) }
  get textContent() { return this.children.map(c => c instanceof Element ? c.textContent : c).join('') }
  get visible() {
    if (this.removed || this.hidden) return []
    return [this, ...this.children.flatMap(c => c instanceof Element ? c.visible : [])]
  }
  querySelector(selector) { return this.visible.find(c => '.' + c.class === selector) }
  focus() {}
  setAttribute(k, v) { this[k] = k === 'hidden' || v }
  removeAttribute(k) { delete this[k] }
  showModal() {}
  close() {}
  remove() { this.removed = true }
  setPointerCapture() {}
  getBoundingClientRect() { return { left: 20, top: 30, width: 300, height: 150 } }
  async decode() {}
  click() { this.dispatchEvent(new Event('click')) }
}

async function open(t, respond) {
  const scope = new AbortController()
  const calls = []
  const body = new Element()
  global.window = new EventTarget()
  global.document = { body, createElement: () => new Element() }
  global.location = { protocol: 'https:' }
  t.after(() => {
    scope.abort()
    delete global.window
    delete global.document
    delete global.location
  })
  t.mock.method(global, 'fetch', async (url, opts) => {
    const data = JSON.parse(opts.body)
    calls.push({ url, method: opts.method, data, keepalive: opts.keepalive })
    return Response.json(await respond(data))
  })
  const reload = t.mock.fn()
  const button = (await ui).tiktokVerificationButton(scope.signal, reload)
  assert.equal(button.type, 'button')
  button.click()
  await next()
  const [dialog] = body.children
  const [, , image, status, tools] = dialog.children
  return { scope, calls, reload, dialog, image, status, tools: tools.children }
}

function pointer(clientX, clientY) {
  return { pointerId: 1, isPrimary: true, button: 0, clientX, clientY, preventDefault() {} }
}

test('comments offer a verification action for verification and empty replies', async () => {
  const { canVerifyTikTok } = await ui
  assert.ok(canVerifyTikTok({ code: 'tiktok_verification' }))
  assert.ok(canVerifyTikTok({ code: 'tiktok_empty_response' }))
  assert.ok(!canVerifyTikTok({ code: 'need_login' }))
})

test('waiting reasons are localised, login leads to account settings and no request is replayed', async t => {
  const cases = [
    ['loading', /还在加载/], ['limited', /资源加载受限/], ['network', /失败或超时/],
    ['http_error', /HTTP 错误 503/], ['ready', /无需反复验证/],
    ['unknown', /当前没有显示可操作的验证/], ['login', /检查.*授权/],
  ]
  let index = 0
  const { status, tools, image, calls, reload } = await open(t, data => {
    if (data.action === 'cancel') return { state:'closed' }
    const [reason] = cases[index++]
    return { state:'waiting', lease, reason, httpStatus: reason === 'http_error' ? 503 : undefined }
  })
  for (const [i, [reason, expected]] of cases.entries()) {
    if (i) {
      tools[0].click()
      await next()
    }
    assert.match(status.textContent, expected)
    assert.ok(image.hidden && !image.src)
    assert.equal(tools[1].hidden, reason === 'login')
    assert.equal(tools[2].hidden, reason !== 'login')
  }
  assert.equal(tools[2].href, '#accounts?mode=tiktok')
  assert.equal(calls.length, cases.length)
  assert.equal(reload.mock.callCount(), 0)
})

test('only explicit clicks and bounded strokes on the displayed frame are sent', async t => {
  const frame = 'c'.repeat(32)
  const { image, status, tools, calls, reload, dialog } = await open(t, data => {
    if (data.action === 'start') return challenge
    if (data.action === 'finish') return { state: 'closed' }
    return data.frame === frame ? { state: 'waiting' } : { ...challenge, frame }
  })
  assert.equal(image.hidden, false)
  image.onpointerdown(pointer(170, 105))
  image.onpointerup(pointer(170, 105))
  await next()
  assert.deepEqual(calls[1].data, { action: 'gesture', lease, frame: challenge.frame, points: [{ x: .5, y: .5 }] })
  image.onpointerdown(pointer(20, 30))
  for (let i = 1; i < 300; i++) image.onpointermove(pointer(20 + i, 30))
  image.onpointerup(pointer(320, 30))
  await next()
  const stroke = calls[2].data
  assert.equal(stroke.frame, frame)
  assert.ok(stroke.points.length <= 64)
  assert.deepEqual(stroke.points[0], { x: 0, y: 0 })
  assert.deepEqual(stroke.points.at(-1), { x: 1, y: 0 })
  assert.ok(image.hidden && !image.src)
  assert.match(status.textContent, /没有显示可操作的验证/)
  assert.equal(reload.mock.callCount(), 0)
  tools[1].click()
  await next()
  assert.equal(dialog.removed, true)
  assert.equal(reload.mock.callCount(), 1)
  assert.deepEqual(calls.map(c => c.data.action), ['start', 'gesture', 'gesture', 'finish'])
  assert.ok(calls.every(c => c.method === 'POST' && c.url === '/api/v1/auth/tiktok/browser'))
})

test('discard cancelled input and invalid images, release once on navigation', async t => {
  const { image, tools, calls, scope, dialog } = await open(t, data =>
    data.action === 'start' ? challenge : { ...challenge, image: 'https://invalid.example/' })
  image.onpointerdown(pointer(170, 105))
  image.onpointercancel()
  image.onpointerup(pointer(170, 105))
  image.onpointerdown(pointer(170, 105))
  image.onpointerup(pointer(330, 105))
  tools[0].click()
  await next()
  assert.ok(image.hidden && !image.src)
  scope.abort()
  dialog.dispatchEvent(new Event('close'))
  assert.deepEqual(calls.map(c => c.data.action), ['start', 'refresh', 'cancel'])
  assert.deepEqual(calls[2].data, { action: 'cancel', lease })
  assert.equal(calls[2].keepalive, true)
})

test('cancel even if the window disappears before start returns', async t => {
  let resolve
  const waiting = new Promise(r => { resolve = r })
  const { image, calls, dialog, reload } = await open(t, () => waiting)
  window.dispatchEvent(new Event('pagehide'))
  resolve(challenge)
  await next()
  assert.ok(dialog.removed && !image.src)
  assert.deepEqual(calls.map(c => c.data.action), ['start', 'cancel'])
  assert.equal(reload.mock.callCount(), 0)
})

test('following tabs retain manual verification, surface partial data and retry failed reads without starting verification', async t => {
  let main
  global.window = Object.assign(new EventTarget(), { scrollTo() {} })
  global.document = {
    documentElement: { dataset: {} },
    querySelector: q => q === 'main' ? { replaceWith(node) { main = node } } : new Element(),
    querySelectorAll: () => [], createElement: () => new Element(),
  }
  global.history = {}
  global.location = { hash:'#feed?mode=tiktok&channel=following_users', protocol:'https:' }
  global.localStorage = {}
  global.matchMedia = () => ({ matches:false })
  t.after(() => {
    window.dispatchEvent(new Event('pagehide'))
    for (const key of ['window','document','history','location','localStorage','matchMedia']) delete global[key]
  })
  const requests = []
  const pages = [
    { error:{ code:'upstream', message:'暂时无法加载' } },
    { notice:'官网只显示部分关注', items:[{ source:'tiktok', id:'author:1', title:'作者甲' }], hasMore:true, nextCursor:'next' },
    { error:{ code:'tiktok_empty_response', message:'HTTP 200，已观察到签名参数' } },
    { items:[{ source:'tiktok', id:'author:2', title:'作者乙' }] },
    { items:[] },
    { error:{ code:'need_login', message:'需要登录' } },
    { error:{ code:'upstream', message:'刚刚在客户端完成了授权' } },
  ]
  t.mock.method(global, 'fetch', async (url, options) => {
    requests.push({ url, method:options?.method || 'GET' })
    if (url === '/session') return Response.json({ protected:true })
    if (url === '/api/v1/modes') return Response.json({ modes:[{ id:'tiktok', label:'TikTok', signedIn:true }] })
    if (url === '/api/v1/auth/status') return Response.json({ modes:{ tiktok:{ signedIn:true } } })
    if (url === '/api/v1/modes/tiktok/channels') return Response.json({ channels:[
      { id:'following_users', title:'关注列表' }, { id:'following', title:'关注作品' },
    ] })
    assert.ok(url.startsWith('/api/v1/modes/tiktok/feed?'))
    const page = pages.shift()
    return Response.json(page, { status: page.error?.code === 'need_login' ? 401 : page.error ? 502 : 200 })
  })
  const find = text => main.visible.find(node => node.children.includes(text))
  const click = async text => { find(text).click(); await next() }
  await import('./static/app.js')
  await next()
  assert.ok(find('服务器人工验证') && find('暂时无法加载'))
  await click('重新加载')
  assert.ok(find('服务器人工验证') && find('作者甲') && find('官网只显示部分关注'))
  assert.ok(main.visible.indexOf(find('官网只显示部分关注')) < main.visible.indexOf(find('作者甲')))
  await click('加载更多')
  assert.ok(find('服务器人工验证') && find('作者甲') && find('HTTP 200，已观察到签名参数'))
  assert.match(main.textContent, /无需反复验证/)
  await click('重试本页')
  assert.ok(find('作者甲') && find('作者乙') && !find('重试本页'))
  assert.equal(requests.filter(r => r.url.includes('cursor=next')).length, 2)
  location.hash = '#feed?mode=tiktok&channel=following'
  window.dispatchEvent(new Event('popstate'))
  await next()
  assert.ok(find('服务器人工验证') && find('暂时没有新的关注作品'))
  await click('刷新')
  assert.ok(!find('服务器人工验证') && find('查看授权步骤'))
  assert.equal(find('授权 TikTok').href, '#accounts?mode=tiktok')
  await click('刷新')
  assert.ok(find('服务器人工验证') && requests.some(r => r.url === '/api/v1/auth/status'))
  assert.equal(pages.length, 0)
  assert.ok(requests.every(r => r.method === 'GET' && !r.url.includes('/browser')))
})
