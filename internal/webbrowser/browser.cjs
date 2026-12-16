'use strict'

// Private stdin/stdout child of the Go core. Never expose page objects, the
// browser protocol, stack traces or any platform credentials through HTTP.
const path = require('node:path')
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
      .map(c => [c.name, c.value]).sort()
    const identity = JSON.stringify(login)
    if (!tiktok || tiktok.page.isClosed() || tiktok.identity !== identity) {
      if (tiktok) await tiktok.page.context().close()
      tiktok = {page: await openPage(false, seeds), identity}
    }
    page = tiktok.page
    if (tiktok.url !== url || !acceptsTikTokPage(page.url())) {
      const result = await page.goto(url, {waitUntil:'domcontentloaded', timeout: 15000})
      if (!result?.ok() || !acceptsTikTokPage(page.url())) throw Error()
      tiktok.url = url
    }
  }
  // The Go adapter owns this expression and returns a serialized JSON value.
  // Verify the execution origin in the same task, including after redirects.
  const origin = JSON.stringify(new URL(url).origin)
  const raw = await page.evaluate('location.origin === ' + origin + ' ? (' + script + ') : null')
  if (typeof raw !== 'string') throw Error()
  const result = {value: JSON.parse(raw)}
  if (!blank) result.cookies = tiktokCookies(await page.context().cookies(site))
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
