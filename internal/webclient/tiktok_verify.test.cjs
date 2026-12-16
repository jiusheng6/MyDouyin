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

async function open(t, respond, comment) {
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
  const button = comment
    ? (await ui).tiktokCommentButton(scope.signal, reload, comment.id, comment)
    : (await ui).tiktokVerificationButton(scope.signal, reload)
  assert.equal(button.type, 'button')
  button.click()
  await next()
  const [dialog] = body.children
  const [, , image, status, tools] = dialog.children
  return { scope, calls, reload, button, dialog, image, status, tools: tools.children }
}

function pointer(clientX, clientY) {
  return { pointerId: 1, isPrimary: true, button: 0, clientX, clientY, preventDefault() {} }
}

test('only an explicit verification response prompts comment verification', async () => {
  const { canVerifyTikTok } = await ui
  assert.ok(canVerifyTikTok({ code: 'tiktok_verification' }))
  assert.ok(!canVerifyTikTok({ code: 'tiktok_empty_response' }))
  assert.ok(!canVerifyTikTok({ code: 'need_login' }))
})

test('empty comments offer one explicit server visit and only retry after return', async t => {
  const id = '7130000023022512389'
  const { button, calls, reload, status, tools } = await open(t, data => {
    if (data.action === 'finish') return { state: 'closed' }
    return { state: 'waiting', lease, reason: data.action === 'start' ? 'ready' : 'comments_open' }
  }, { code: 'tiktok_empty_response', id })
  const [refresh, done, , comments] = tools
  assert.equal(button.textContent, '在服务器检查评论')
  assert.deepEqual(calls.map(c => c.data), [{ action: 'start' }])
  assert.equal(comments.textContent, '打开该视频评论')
  assert.ok(!comments.hidden)
  assert.match(status.textContent, /服务器会访问 TikTok.*当前视频.*打开评论区/)
  comments.click()
  comments.click()
  await next()
  assert.ok(comments.hidden)
  assert.match(status.textContent, /官网已显示评论/)
  assert.equal(calls[1].url, '/api/v1/auth/tiktok/browser')
  assert.equal(calls[1].method, 'POST')
  assert.deepEqual(calls[1].data, { action: 'open_comments', lease, videoId: id })
  refresh.click()
  await next()
  comments.click()
  assert.ok(comments.hidden)
  assert.equal(reload.mock.callCount(), 0)
  done.click()
  await next()
  assert.deepEqual(calls.map(c => c.data.action), ['start', 'open_comments', 'refresh', 'finish'])
  assert.equal(reload.mock.callCount(), 1)
})

test('comment visits are unavailable during a challenge or login and do not repeat on missing controls', async t => {
  const { button, status, tools, calls } = await open(t, data => {
    if (data.action === 'start') return challenge
    if (data.action === 'open_comments') return { state: 'waiting', reason: 'comments_missing' }
    return { state: 'waiting', reason: calls.length === 2 ? 'login' : 'ready' }
  }, { code: 'tiktok_verification', id: '123' })
  assert.equal(button.textContent, '服务器人工验证')
  const [refresh, , account, comments] = tools
  assert.ok(comments.hidden)
  comments.click()
  refresh.click()
  await next()
  assert.ok(!account.hidden && comments.hidden)
  comments.click()
  refresh.click()
  await next()
  assert.ok(!comments.hidden)
  comments.click()
  await next()
  assert.ok(comments.hidden)
  assert.match(status.textContent, /未看到评论入口或验证/)
  refresh.click()
  await next()
  assert.ok(comments.hidden)
  assert.deepEqual(calls.map(c => c.data.action), ['start', 'refresh', 'refresh', 'open_comments', 'refresh'])
})

test('invalid video IDs and unrelated errors never offer a server visit', async t => {
  const { tiktokCommentButton } = await ui
  for (const id of ['', '0', '01', '1'.repeat(21), 123, '123?url=', 'https://example.org/']) {
    assert.equal(tiktokCommentButton(null, null, id, { code: 'tiktok_empty_response' }), null)
  }
  assert.equal(tiktokCommentButton(null, null, '123', { code: 'need_login' }), null)
  const { tools, calls } = await open(t, () => ({ state: 'waiting', reason: 'ready', lease }))
  assert.ok(tools[3].hidden)
  tools[3].click()
  assert.equal(calls.length, 1)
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
    if (reason === 'ready') {
      assert.match(status.textContent, /接口要求验证.*没有弹窗/)
      assert.equal(tools[1].textContent, '返回并重试')
    }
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
