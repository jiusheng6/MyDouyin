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
  setAttribute(k, v) { this[k] = v }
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

test('only verification and empty responses offer the extra action', async () => {
  const { canVerifyTikTok } = await ui
  assert.ok(canVerifyTikTok({ code: 'tiktok_verification' }))
  assert.ok(canVerifyTikTok({ code: 'tiktok_empty_response' }))
  assert.ok(!canVerifyTikTok({ code: 'need_login' }))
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
