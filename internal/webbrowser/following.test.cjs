'use strict'

const {test} = require('node:test')
const assert = require('node:assert/strict')
const {readFileSync} = require('node:fs')
const {join} = require('node:path')

// Run the exact embedded script, including the async JSON wrapper in bridgeEval.
// No credentials, platform documents or network access are required.
const script = readFileSync(join(__dirname, '..', 'core', 'tiktok_following.js'), 'utf8')
const evaluate = '(async () => { ' + script + '\n})().then(v => JSON.stringify(v === undefined ? null : v))'
const url = 'https://www.tiktok.com/following'
const identity = `<script type="application/json" id="__UNIVERSAL_DATA_FOR_REHYDRATION__">
  {"__DEFAULT_SCOPE__":{"webapp.app-context":{"user":{"uniqueId":"viewer","secUid":"fixture-id"}}}}
</script>`
const section = '<aside data-e2e="following-accounts"><a href="/@reader">Reader</a></aside>'
const followed = (id, title, desc = id) => `<li>
  <a data-e2e="following-user-button" href="/@${id}">
    <button>
      <span data-e2e="following-user-avatar"><img src="https://images.invalid/${id}.webp"></span>
      <span data-e2e="following-user-title">${title}</span>
      <span data-e2e="following-user-desc">${desc}</span>
    </button>
  </a>
</li>`

test('read-only TikTok following preview in offline Chromium', {
  skip: !process.env.MYDOUYIN_TEST_CHROMIUM,
}, async t => {
  const {chromium} = require(join(process.env.NODE_PATH, 'playwright-core'))
  const engine = await chromium.launch({
    executablePath:process.env.MYDOUYIN_TEST_CHROMIUM, chromiumSandbox:true, headless:true,
    args:['--host-resolver-rules=MAP * ~NOTFOUND'],
  })
  t.after(() => engine.close())
  const context = await engine.newContext({offline:true, serviceWorkers:'block', acceptDownloads:false})
  const page = await context.newPage()
  let html
  await context.route('**/*', route => {
    const request = route.request()
    if (!request.isNavigationRequest() || request.url() !== url) return route.abort()
    return route.fulfill({contentType:'text/html; charset=utf-8', body:html})
  })
  const read = async body => {
    html = '<!doctype html><meta charset="utf-8"><body>' + body + '</body>'
    await page.goto(url)
    return JSON.parse(await page.evaluate(evaluate))
  }

  await t.test('marked following links take priority over headings, feed and suggested cards', async () => {
    const result = await read(identity + section + `
      <main><a href="/@feed_only">Author</a></main>
      <nav>
        <p data-e2e="following-accounts">Following accounts</p>
        <div><ul>
          <li><a href="/@suggested">Suggestion</a><button data-e2e="card-followbutton">Follow</button></li>
          ${followed('first.user', '昵称', '@First.User')}
          ${followed('FIRST.USER', 'Duplicate')}
          ${followed('viewer', 'Self')}
          ${followed('changed', 'Stale row', 'previous')}
          <li><a data-e2e="following-user-button" href="/@suggestion"><button data-e2e="card-followbutton">Follow</button></a></li>
          <li><a data-e2e="following-user-button" href="/@videolink/video/123">Video</a></li>
          <li><a data-e2e="following-user-button" href="https://elsewhere.invalid/@bad">External</a></li>
        </ul></div>
        <ul hidden>${followed('hidden', 'Hidden')}</ul>
        <ul data-e2e="recommend-list">${followed('other', 'Other')}</ul>
      </nav>
    `)
    assert.deepEqual(result, {state:'ready', handle:'viewer', secUid:'fixture-id', accounts:[
      {handle:'first.user', name:'昵称', avatar:'https://images.invalid/first.user.webp'},
    ]})
  })

  await t.test('the sidebar can hydrate after the initial two seconds', async () => {
    const result = await read(identity + `<aside>
      <p data-e2e="following-accounts">Following accounts</p>
      <ul id="rows"><li><a href="/@suggested">Unmarked account</a></li></ul>
    </aside><script>
      setTimeout(() => document.getElementById('rows').innerHTML = ${JSON.stringify(followed('late', 'Late'))}, 2200)
    </script>`)
    assert.deepEqual(result.accounts, [{handle:'late',name:'Late',avatar:'https://images.invalid/late.webp'}])
  })

  await t.test('late verification stops the waiting read', async () => {
    const result = await read(identity + `<script>
      setTimeout(() => document.body.innerHTML += '<div id="captcha-container">Verify</div>', 100)
    </script>`)
    assert.deepEqual(result, {state:'verification'})
  })

  await t.test('only visible same-origin profile links from following sections', async () => {
    const result = await read(identity + `
      <nav><a data-e2e="nav-profile" href="/@fallback">My profile</a></nav>
      <main><a href="/@feed_only">Feed author</a></main>
      <aside data-e2e="following-accounts-list">
        <a href="/@first.user"><span data-e2e="user-nickname">  First  </span></a>
        <a href="/@first.user">Duplicate</a>
        <a href="https://www.tiktok.com/@second_2/">Second</a>
        <a href="https://www.tiktok.com.example/@external">Other origin</a>
        <a href="http://www.tiktok.com/@insecure">Plain HTTP</a>
        <a href="/@video/video/123">Video</a>
        <a href="/@invalid-name">Bad handle</a>
        <div data-e2e="suggested-accounts"><a href="/@suggested">Suggested</a></div>
        <a data-e2e="recommend-item" href="/@recommended">Recommended</a>
        <ul><li><a href="/@suggestedcard">Suggested</a><button data-e2e="card-followbutton">Follow</button></li></ul>
        <div hidden><a href="/@hidden">Hidden</a></div>
        <div aria-hidden="true"><a href="/@aria">Hidden</a></div>
        <a style="display:none" href="/@none">Hidden</a>
        <a style="visibility:hidden" href="/@invisible">Hidden</a>
        <div style="opacity:0"><a href="/@transparent">Hidden</a></div>
      </aside>
      <div id="captcha-container" hidden>Not visible</div>
      <button data-e2e="top-login-button" hidden>Not visible</button>
    `)
    assert.deepEqual(result, {state:'ready', handle:'viewer', secUid:'fixture-id', accounts:[
      {handle:'first.user', name:'First', avatar:''},
      {handle:'second_2', name:'second_2', avatar:''},
    ]})
  })

  await t.test('profile navigation can identify the viewer, with a localized sidebar heading', async () => {
    const result = await read(`<nav>
      <a data-e2e="nav-profile" href="/@viewer">账号</a>
      <h3>推荐账号</h3><ul><li><a href="/@suggested">推荐</a></li></ul>
      <h3>关注的账号</h3><ul><li><a href="/@creator">关注</a></li></ul>
    </nav>`)
    assert.deepEqual(result, {state:'ready', handle:'viewer', secUid:'',
      accounts:[{handle:'creator', name:'creator', avatar:''}]})
  })

  await t.test('login and verification pages do not return account data', async () => {
    const body = identity + section
    assert.deepEqual(await read(body + '<button data-e2e="top-login-button">Login</button>'), {state:'login'})
    assert.deepEqual(await read(body + '<div id="captcha-container">Fixture</div>'), {state:'verification'})
  })

  await t.test('a visible following list alone cannot identify the signed-in viewer', async () => {
    assert.deepEqual(await read(section), {state:'unavailable'})
  })
})
