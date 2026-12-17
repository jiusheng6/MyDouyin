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
