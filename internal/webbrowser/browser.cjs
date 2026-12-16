'use strict'

// Private stdin/stdout child of the Go core. Never expose page objects, the
// browser protocol, stack traces or any platform credentials through HTTP.
const path = require('node:path')
const {createHash} = require('node:crypto')
const {createInterface} = require('node:readline')
const blankURL = 'https://www.youtube.com/robots.txt'
const site = 'https://www.tiktok.com'
const assets = ['tiktok.com', 'tiktokcdn.com', 'tiktokcdn-us.com', 'tiktokcdn-eu.com',
  'tiktokv.com', 'tiktokv.us', 'tiktokstatic.com', 'ttwstatic.com']
let browser, youtube, tiktok

function acceptsTikTokPage(url) {
  const u = new URL(url)
  return u.origin === site && !u.username && !u.password &&
    ['/', '/explore', '/live', '/foryou'].includes(u.pathname)
}

async function openPage(blank, cookies) {
  const context = await browser.newContext({acceptDownloads: false, serviceWorkers: 'block', offline: blank})
  await context.routeWebSocket('**/*', socket => socket.close())
  await context.route('**/*', async route => {
    const request = route.request()
    // YouTube uses an empty origin document. Its resources are provided by
    // the existing Go adapter, so this page never needs network access.
    if (blank) {
      if (request.url() === blankURL && request.isNavigationRequest()) {
        return route.fulfill({contentType: 'text/html', body: '<!doctype html><title>Web</title>'})
      }
      return route.abort()
    }
    const u = new URL(request.url())
    if (u.protocol !== 'https:' || u.port || u.username || u.password ||
        !assets.some(host => u.hostname === host || u.hostname.endsWith('.' + host))) {
      return route.abort()
    }
    if (request.isNavigationRequest() && !acceptsTikTokPage(request.url())) return route.abort()
    if (['media', 'image', 'font'].includes(request.resourceType())) return route.abort()
    return route.continue()
  })
  const page = await context.newPage()
  context.on('page', popup => { if (popup !== page) popup.close().catch(() => {}) })
  if (cookies.length) await context.addCookies(cookies)
  return page
}

function tiktokCookies(input) {
  return input.filter(c => ['.tiktok.com', 'tiktok.com', 'www.tiktok.com'].includes(c.domain) &&
    c.name && (!c.expires || c.expires < 0 || c.expires > Date.now() / 1000))
    .map(c => ({
      name: c.name, value: c.value, domain: c.domain, path: c.path || '/',
      expires: c.expires > 0 ? Math.floor(c.expires) : -1, httpOnly: !!c.httpOnly, secure: true,
    }))
}

function cookieKey(cookies) {
  // Cookies are normalized above, but the browser can return them in any order.
  const entries = cookies.map(c => JSON.stringify(c)).sort()
  return createHash('sha256').update(JSON.stringify(entries)).digest('hex')
}

function appReady() {
  // Observe normal page loading only. An app shell or an interstitial may
  // finish navigating before the feed is visible.
  return document.readyState === 'complete' &&
    !!document.querySelector('video, main [data-e2e], a[href*="/video/"]')
}

async function waitForApp(page) {
  try {
    const ready = await page.waitForFunction(appReady, null, {polling: 100, timeout: 2500})
    await ready.dispose()
    return true
  } catch (error) {
    // A missing feed is inconclusive. Keep the platform's actual response.
    if (error.name === 'TimeoutError') return false
    throw error
  }
}

async function execute({url, blank, script, cookies = []}) {
  let page
  if (blank) {
    if (url !== blankURL || cookies.length) throw Error()
    if (!youtube || youtube.isClosed()) {
      youtube = await openPage(true, [])
      await youtube.goto(blankURL, {waitUntil: 'domcontentloaded'})
    }
    page = youtube
  } else {
    if (!acceptsTikTokPage(url)) throw Error()
    const seeds = tiktokCookies(cookies)
    const login = seeds.filter(c => ['sessionid', 'sessionid_ss', 'sid_tt'].includes(c.name))
      .map(c => [c.name, c.value])
    const identity = cookieKey(login)
    const key = cookieKey(seeds)
    // Eval and Cookies arrive with the same original seeds. The next Eval
    // normally brings back our output. Only new external seeds require a
    // fresh context, including reauthorization of an existing account.
    if (!tiktok || tiktok.page.isClosed() || tiktok.identity !== identity ||
        (key !== tiktok.inputKey && key !== tiktok.outputKey)) {
      if (tiktok) await tiktok.page.context().close()
      tiktok = {page: await openPage(false, seeds), identity}
    }
    tiktok.inputKey = key
    page = tiktok.page
    if (tiktok.url !== url || !acceptsTikTokPage(page.url())) {
      const result = await page.goto(url, {waitUntil:'domcontentloaded', timeout: 15000})
      if (!result?.ok() || !acceptsTikTokPage(page.url())) throw Error()
      tiktok.ready = await waitForApp(page)
      tiktok.url = url
    } else {
      tiktok.ready = await page.evaluate(appReady)
    }
  }
  // The Go adapter owns this expression and returns a serialized JSON value.
  // Verify the execution origin in the same task, including after redirects.
  const origin = JSON.stringify(new URL(url).origin)
  const raw = await page.evaluate('location.origin === ' + origin + ' ? (' + script + ') : null')
  if (typeof raw !== 'string') throw Error()
  const result = {value: JSON.parse(raw)}
  if (!blank) {
    // Filtering by the root URL would drop cookies scoped to other paths.
    result.cookies = tiktokCookies(await page.context().cookies())
    tiktok.outputKey = cookieKey(result.cookies)
    const value = result.value
    if (value && typeof value === 'object' &&
        (Object.hasOwn(value, 'hasBogus') || Object.hasOwn(value, 'hasGnarly') || value.ttDiagnostics === true)) {
      value.pageReady = tiktok.ready
    }
  }
  return result
}

async function main() {
  const {chromium} = require(path.join(process.env.NODE_PATH, 'playwright-core'))
  browser = await chromium.launch({
    executablePath: process.env.CHROME,
    headless: true,
    chromiumSandbox: true,
    args: [
      '--mute-audio',
      // Restrict DNS as well as requests, including redirected resources.
      '--host-resolver-rules=' + ['MAP * ~NOTFOUND',
        ...assets.flatMap(host => ['EXCLUDE ' + host, 'EXCLUDE *.' + host])].join(', '),
    ],
    timeout: 12000,
  })
  const lines = createInterface({input:process.stdin, crlfDelay:Infinity})
  lines.on('close', () => browser.close().catch(() => {}))
  for await (const line of lines) {
    let result
    try {
      result = await execute(JSON.parse(line))
    } catch {
      result = {error:'page'}
    }
    process.stdout.write(JSON.stringify(result) + '\n')
  }
}
main().catch(error => {
  // Use an error class only. Chromium logs can include sensitive URLs.
  const code = error.code === 'MODULE_NOT_FOUND' ? 'module'
    : /sandbox|namespace|zygote|operation not permitted/i.test(error.message) ? 'sandbox' : 'browser'
  process.stdout.write(JSON.stringify({error:code}) + '\n')
  process.exitCode = 1
  browser?.close().catch(() => {})
})
