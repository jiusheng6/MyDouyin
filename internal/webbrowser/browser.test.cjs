'use strict'

const {test} = require('node:test')
const assert = require('node:assert/strict')
const {readFileSync} = require('node:fs')
const {Readable} = require('node:stream')
const {join} = require('node:path')
const vm = require('node:vm')
const source = readFileSync(join(__dirname, 'browser.cjs'), 'utf8')
const origin = 'https://www.tiktok.com'
const scoped = {domain: '.tiktok.com', path: '/api/', name: 'sample', value: 'test'}
const auth = {...scoped, name: 'sessionid', path: '/'}

// Exercise the real line protocol with an in-memory page and cookie jar.
// No browser, external modules, credentials or network are used.
async function run(requests, failure, hideAfterFirst = false) {
  const replies = [], contexts = [], waits = []
  const document = {readyState: 'interactive', querySelector: () => null}
  const browser = {
    close() { return Promise.resolve() },
    newContext() {
      const jar = []
      contexts.push(jar)
      const context = {
        routeWebSocket() {}, route() {}, on() {}, close() {},
        addCookies(seeds) { jar.push(...seeds) },
        cookies(url) {
          return url ? [] : [...jar.filter(c => c.name !== scoped.name), scoped, {...scoped, domain: 'invalid.tiktok.com'},
            {...scoped, domain: 'tiktok.com.example'}, {...scoped, expires: 1}]
        },
        newPage() { return page },
      }
      const page = {
        context: () => context, isClosed: () => false, url: () => origin + '/explore',
        goto() {
          document.readyState = 'interactive'
          document.querySelector = () => null
          return {ok: () => true}
        },
        waitForFunction(fn, _, opts) {
          waits.push(opts.timeout)
          assert.equal(fn(), false)
          document.readyState = 'complete'
          assert.equal(fn(), false)
          if (failure) throw Object.assign(new Error(), {name: failure})
          document.querySelector = () => ({})
          assert.equal(fn(), true)
          return {dispose() {}}
        },
        evaluate(code) {
          if (typeof code === 'function') return code()
          document.querySelector = () => hideAfterFirst ? null : ({})
          return vm.runInNewContext(code, {location: {origin}})
        },
      }
      return context
    },
  }
  const lines = requests.map(([value, cookies]) => JSON.stringify({
    url: origin + '/explore', script: JSON.stringify(JSON.stringify(value)), cookies,
  }) + '\n')
  await vm.runInNewContext(source, {
    URL, document,
    require(name) {
      if (name.startsWith('node:')) return require(name)
      assert.equal(name, join('stub', 'playwright-core'))
      return {chromium: {launch: () => browser}}
    },
    process: {env: {NODE_PATH: 'stub'}, stdin: Readable.from(lines),
      stdout: {write(line) { replies.push(JSON.parse(line)) }}},
  })
  return {replies, contexts, waits}
}

test('wait once, keep scoped cookies, accept both repeated seeds and browser updates', async () => {
  const {replies, contexts, waits} = await run([
    [{hasBogus: false}, [auth]], [null, [auth]], [{hasGnarly: false}, [scoped, auth]], [{data: true}, [auth, scoped]],
  ])
  assert.equal(contexts.length, 1)
  assert.deepEqual(waits, [2500])
  assert.deepEqual(replies.map(r => r.value), [
    {hasBogus: false, pageReady: true}, null, {hasGnarly: false, pageReady: true}, {data: true},
  ])
  assert.deepEqual(replies[0].cookies, [auth, scoped].map(c => ({...c, expires: -1, secure: true, httpOnly: false})))
})

test('same account reauthorization refreshes the page without rebuilding on reordering', async () => {
  const changed = {...scoped, value: 'updated'}
  const {contexts} = await run([
    [null, [auth, scoped]], [null, [scoped, auth]], [null, [auth, changed]], [null],
  ])
  assert.deepEqual(contexts.map(jar => jar.map(c => c.value)), [['test', 'test'], ['test', 'updated'], []])
})

test('timeout keeps the platform response, later readiness is observed without waiting again', async () => {
  const request = [{ttDiagnostics: true, status: 200}]
  const {replies, waits} = await run([request, request], 'TimeoutError')
  assert.deepEqual(waits, [2500])
  assert.deepEqual(replies[0].value, {ttDiagnostics: true, status: 200, pageReady: false})
  assert.equal(replies[1].value.pageReady, true)
  assert.deepEqual((await run([request], 'OtherError')).replies, [{error: 'page'}])
})

test('a previously ready page can stop displaying content', async () => {
  const request = [{ttDiagnostics: true}]
  const {replies, waits} = await run([request, request], null, true)
  assert.deepEqual(waits, [2500])
  assert.deepEqual(replies.map(r => r.value.pageReady), [true, false])
})
