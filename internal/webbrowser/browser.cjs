'use strict'

// Private stdin/stdout child of the Go core. Never expose page objects, the
// browser protocol, stack traces or any platform credentials through HTTP.
const path = require('node:path')
const {createHash, randomBytes} = require('node:crypto')
const {Buffer} = require('node:buffer')
const {createInterface} = require('node:readline')
const blankURL = 'https://www.youtube.com/robots.txt'
const site = 'https://www.tiktok.com'
const manualURL = site + '/following'
const maxStorage = 5 * 1024 * 1024
const assets = ['tiktok.com', 'tiktokcdn.com', 'tiktokcdn-us.com', 'tiktokcdn-eu.com',
  'tiktokv.com', 'tiktokv.us', 'tiktokstatic.com', 'ttwstatic.com']
let browser, youtube, tiktok

function acceptsTikTokPage(url) {
  const u = new URL(url)
  return u.origin === site && !u.username && !u.password &&
    ['/', '/explore', '/live', '/foryou'].includes(u.pathname)
}

// Navigation during a manual verification is still restricted to the
// first-party site. A verification document can only be a direct child.
function mainPage(url) {
  const u = new URL(url)
  return acceptsTikTokPage(url) || (u.origin === site && !u.username && !u.password &&
    (u.pathname === '/following' || u.pathname === '/following/'))
}

function verificationFrame(url) {
  const u = new URL(url)
  return !u.username && !u.password &&
    [site, 'https://verify.tiktok.com', 'https://verify-sg.tiktok.com', 'https://verify-va.tiktok.com'].includes(u.origin) &&
    /^\/(captcha|verify|verifycenter)(\/|$)/i.test(u.pathname)
}

function allowNavigation(request, page, session) {
  if (!session.manual) {
    if (request.url() === manualURL) return session.following && request.frame() === page.mainFrame()
    return acceptsTikTokPage(request.url())
  }
  const frame = request.frame()
  if (frame === page.mainFrame()) return mainPage(request.url())
  return frame.parentFrame() === page.mainFrame() && verificationFrame(request.url())
}

function originState(origins) {
  if (!Array.isArray(origins)) return
  const values = origins.filter(o => o?.origin === site).map(o => ({
    origin: site, localStorage: o.localStorage, indexedDB: o.indexedDB,
  }))
  if (values.length !== 1 || values.some(o => !Array.isArray(o.localStorage) ||
      (o.indexedDB !== undefined && !Array.isArray(o.indexedDB)) ||
      (!o.localStorage.length && !o.indexedDB?.length))) return
  if (Buffer.byteLength(JSON.stringify(values)) <= maxStorage) return values
}

async function openPage(blank, cookies, session, origins) {
  const options = {acceptDownloads: false, serviceWorkers: 'block', offline: blank}
  let context
  const saved = session?.scope && originState(origins)
  if (saved?.length) {
    try {
      context = await browser.newContext({...options, storageState: {cookies: [], origins: saved}})
    } catch {
      // A version-incompatible storage snapshot must not invalidate a login.
      session.restoreFailed = true
    }
  }
  context ??= await browser.newContext(options)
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
    const kind = request.resourceType()
    if (u.protocol !== 'https:' || u.port || u.username || u.password ||
        !assets.some(host => u.hostname === host || u.hostname.endsWith('.' + host))) {
      if (session.manual && (kind === 'script' || kind === 'stylesheet')) session.manual.limited = true
      return route.abort()
    }
    if (request.isNavigationRequest()) {
      try {
        if (!allowNavigation(request, page, session)) {
          if (session.manual && request.frame() === page.mainFrame()) {
            session.manual.blocked = u.origin === site && /^\/login(\/|$)/.test(u.pathname) ? 'login' : 'limited'
          }
          return route.abort()
        }
      } catch { return route.abort() }
    }
    if (kind === 'media' || (!session?.manual && (kind === 'image' || kind === 'font'))) return route.abort()
    return route.continue()
  })
  const page = await context.newPage()
  context.on('page', popup => { if (popup !== page) popup.close().catch(() => {}) })
  if (!blank) {
    // Preserve only a coarse failure signal, never request details.
    const failed = req => {
      if (session.manual && ['script', 'stylesheet'].includes(req.resourceType())) session.manual.network = true
    }
    page.on('requestfailed', failed)
    page.on('response', response => { if (response.status() >= 400) failed(response.request()) })
  }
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

// Keep the view tied to a live, compact verification element. A whole page,
// iframe, generic modal or login form is never an acceptable fallback.
const verificationWidgets = [
  '#captcha-container', '#captcha_container', '#captcha', '#verifycenter', '#verify-bar',
  '#captcha-verify-container-main-page', '#captcha_verify_container', '.captcha_verify_container',
].join(',')
const samplePoints = [[.1,.1], [.1,.9], [.5,.5], [.9,.1], [.9,.9]].map(([x,y]) => ({x,y}))

// Page function. Test the actual hit targets again on each user input.
function foreground(el, {href, points, outer, input, selectors}) {
  if (!el.isConnected || location.href !== href) return false
  const rect = el.getBoundingClientRect()
  if (rect.width <= 0 || rect.height <= 0 || rect.left < 0 || rect.top < 0 ||
      rect.right > innerWidth || rect.bottom > innerHeight) return false
  if (!outer && (!el.matches(selectors) || !['DIV','FORM','MAIN','SECTION'].includes(el.tagName) ||
      el.querySelector('iframe, input:not([type=hidden]), textarea, [contenteditable=true]'))) return false
  for (const p of points) {
    const x = outer ? p.x : rect.left + p.x * rect.width
    const y = outer ? p.y : rect.top + p.y * rect.height
    const top = document.elementFromPoint(x, y)
    if (!top || !el.contains(top)) return false
    if (input && top.closest('a, input, textarea, select, [contenteditable=true]')) return false
  }
  return true
}

function absolute(box, p) {
  return {x: box.x + p.x * box.width, y: box.y + p.y * box.height}
}

async function stillVisible(page, view, input) {
  const {node, outer, box, pageURL, frameURL} = view
  try {
    if (page.url() !== pageURL || !mainPage(pageURL) || (outer && !verificationFrame(frameURL))) return false
    const current = await node.boundingBox()
    if (!current || ['x','y','width','height'].some(k => current[k] !== box[k])) return false
    const points = input || samplePoints
    if (outer && !await outer.evaluate(foreground, {
      href:pageURL, points:points.map(p => absolute(box,p)), outer:true, input:!!input,
    })) return false
    return await node.evaluate(foreground, {href:frameURL, points, input:!!input, selectors:verificationWidgets})
  } catch { return false }
}

async function releaseView(view) {
  if (!view) return
  await view.node.dispose().catch(() => {})
  if (view.outer) await view.outer.dispose().catch(() => {})
}

async function findView(page) {
  const pageURL = page.url()
  if (!mainPage(pageURL)) return
  const viewport = page.viewportSize()
  for (const frame of page.frames()) {
    const frameURL = frame.url()
    if (frame !== page.mainFrame() &&
        (frame.parentFrame() !== page.mainFrame() || !verificationFrame(frameURL))) continue
    const nodes = await frame.$$(verificationWidgets).catch(() => [])
    let found
    for (const node of nodes) {
      if (!found) {
        const box = await node.boundingBox().catch(() => null)
        if (box && box.width >= 130 && box.height >= 50 && box.width <= 740 && box.height <= 690 &&
            box.x >= 0 && box.y >= 0 && box.x + box.width <= viewport.width &&
            box.y + box.height <= viewport.height && box.width * box.height <= .65 * viewport.width * viewport.height) {
          const outer = frame === page.mainFrame() ? null : await frame.frameElement().catch(() => null)
          const view = {pageURL, frameURL, box, node, outer}
          if ((frame === page.mainFrame() || outer) && await stillVisible(page, view)) {
            found = view
            continue
          }
          if (outer) await outer.dispose().catch(() => {})
        }
      }
      await node.dispose().catch(() => {})
    }
    if (found) return found
  }
}

// One direct user gesture, no generated path, retries or automatic clicks.
async function relayGesture(page, view, {frame, points}) {
  if (!view || !frame || frame !== view.id || !Array.isArray(points) ||
      points.length < 1 || points.length > 64 ||
      !points.every(p => [p?.x,p?.y].every(v => Number.isFinite(v) && v >= 0 && v <= 1))) return
  if (!await stillVisible(page, view, points)) return
  let pressed = false
  try {
    for (const p of points) {
      // Stay just inside the element for a gesture exactly on an edge.
      const point = {x: Math.min(.999, Math.max(.001, p.x)), y: Math.min(.999, Math.max(.001, p.y))}
      if (!await stillVisible(page, view, [point])) return
      const {x,y} = absolute(view.box, point)
      await page.mouse.move(x,y)
      if (!pressed) {
        if (!await stillVisible(page, view, [point])) return
        await page.mouse.down()
        pressed = true
      }
    }
    if (!await stillVisible(page, view, points.slice(-1))) return
    await page.mouse.up()
    pressed = false
  } finally {
    // If the target vanished mid-drag, never release onto the underlying UI.
    if (pressed) await page.close().catch(() => {})
  }
}

// Inspect only the site's public page readiness and sign-in affordances.
// A login redirect is reported as such, never shown or made interactive.
async function waitingView(session) {
  const {page, manual} = session
  if (manual.httpStatus) return {state:'waiting', reason:'http_error', httpStatus:manual.httpStatus}
  if (manual.blocked) return {state:'waiting', reason:manual.blocked}
  if (manual.failed) return {state:'waiting', reason:'network'}
  if (!mainPage(page.url())) return {state:'waiting', reason:'limited'}
  try {
    const login = await page.evaluate(() => {
      const el = document.querySelector('[data-e2e="top-login-button"], [data-e2e="nav-login-button"], [data-e2e="login-modal"]')
      return !!el && el.getClientRects().length > 0
    })
    if (login) return {state:'waiting', reason:'login'}
    session.ready = await page.evaluate(appReady)
    if (session.ready) return {state:'waiting', reason:'ready'}
  } catch { /* A pending navigation may replace the current document. */ }
  return {state:'waiting', reason:manual.limited ? 'limited' : manual.network ? 'network' : 'loading'}
}

async function manualView(session, verify) {
  const page = session.page
  session.following = false
  const prior = session.manual
  const previous = prior?.view
  session.manual = undefined
  try {
    if (verify.action === 'finish' || verify.action === 'cancel') return {state:'closed'}
    session.manual = verify.action === 'start' ? {} : prior
    session.manual.view = undefined
    if (verify.action === 'gesture') await relayGesture(page, previous, verify)
  } finally {
    await releaseView(previous)
  }
  if (page.isClosed()) return {state:'closed'}
  let view = await findView(page)
  const manual = session.manual
  const retry = verify.action === 'refresh' && (manual.failed || manual.httpStatus)
  if ((verify.action === 'start' || retry) && !view) {
    // A challenge may only be mounted by the site's own UI. This is the
    // only additional top-level destination allowed during manual access.
    session.url = undefined
    session.ready = false
    session.pageFailed = true
    session.manual = {}
    try {
      const response = await page.goto(manualURL, {waitUntil:'domcontentloaded', timeout:15000})
      const u = new URL(page.url())
      if (!mainPage(page.url())) {
        session.manual.blocked = u.origin === site && /^\/login(\/|$)/.test(u.pathname) ? 'login' : 'limited'
      } else if (!response?.ok()) {
        const status = response?.status()
        if (Number.isInteger(status) && status >= 400 && status <= 599) session.manual.httpStatus = status
        else session.manual.failed = true
      } else {
        session.ready = await waitForApp(page)
        session.pageFailed = false
      }
    } catch {
      if (page.isClosed()) return {state:'closed'}
      if (!session.manual.blocked) session.manual.failed = true
      return waitingView(session)
    }
    view = await findView(page)
  }
  if (!view) return waitingView(session)
  try {
    const image = await page.screenshot({type:'jpeg', quality:86, scale:'css', clip:view.box, timeout:3000})
    if (image.length > 1024 * 1024 || !await stillVisible(page, view)) return {state:'waiting', reason:'limited'}
    view.id = randomBytes(16).toString('hex')
    session.manual.view = view
    return {state:'challenge', frame:view.id, image:'data:image/jpeg;base64,' + image.toString('base64')}
  } finally {
    if (!view.id) await releaseView(view)
  }
}

async function withState(value, session) {
  const context = session.page.context()
  // Filtering by the root URL would drop cookies scoped to other paths.
  const cookies = tiktokCookies(await context.cookies())
  session.outputKey = cookieKey(cookies)
  const result = {value, cookies}
  if (session.scope && !session.pageFailed && (!session.restoreFailed || session.ready)) {
    try {
      const state = await context.storageState({indexedDB:true})
      result.origins = originState(state.origins)
      if (result.origins) session.restoreFailed = false
    } catch { /* Keep the previous encrypted snapshot on transient errors. */ }
  }
  return result
}

async function execute({url, blank, script, cookies = [], scope = '', origins, verify}) {
  let page
  if (blank) {
    if (url !== blankURL || cookies.length || scope || verify || origins?.length) throw Error()
    if (!youtube || youtube.isClosed()) {
      youtube = await openPage(true, [])
      await youtube.goto(blankURL, {waitUntil: 'domcontentloaded'})
    }
    page = youtube
  } else {
    const following = url === manualURL
    if (!following && !acceptsTikTokPage(url)) throw Error()
    const seeds = tiktokCookies(cookies)
    const login = seeds.filter(c => ['sessionid', 'sessionid_ss', 'sid_tt'].includes(c.name))
      .map(c => [c.name, c.value])
    if (typeof scope !== 'string' || (scope && !login.length)) throw Error()
    if ((following || verify) && (!scope ||
        !seeds.some(c => c.path === '/' && c.value && ['sessionid','sessionid_ss','sid_tt'].includes(c.name)))) throw Error()
    if (verify && (url !== site + '/explore' || script ||
        !['start','refresh','gesture','finish','cancel'].includes(verify.action))) throw Error()
    const identity = cookieKey(login)
    const key = cookieKey(seeds)
    // Eval and Cookies arrive with the same original seeds. The next Eval
    // normally brings back our output. Only new external seeds require a
    // fresh context, including reauthorization of an existing account.
    const replace = !tiktok || tiktok.page.isClosed() || tiktok.identity !== identity || tiktok.scope !== scope ||
      (key !== tiktok.inputKey && key !== tiktok.outputKey)
    if (verify && verify.action !== 'start' && (replace || !tiktok.manual)) return {value:{state:'closed'}}
    if (replace) {
      if (tiktok) await tiktok.page.context().close()
      tiktok = {identity, scope}
      tiktok.page = await openPage(false, seeds, tiktok, origins)
    }
    tiktok.inputKey = key
    page = tiktok.page
    if (verify) return withState(await manualView(tiktok, verify), tiktok)
    // A regular eval after the gateway lease expires also invalidates the view.
    await releaseView(tiktok.manual?.view)
    tiktok.manual = undefined
    tiktok.following = following
    const matchesPage = () => following ? page.url() === manualURL : acceptsTikTokPage(page.url())
    if (tiktok.url !== url || !matchesPage()) {
      const result = await page.goto(url, {waitUntil:'domcontentloaded', timeout: 15000})
      if (!result?.ok() || !matchesPage()) throw Error()
      tiktok.pageFailed = false
      tiktok.ready = await waitForApp(page)
      tiktok.url = url
    } else {
      tiktok.ready = await page.evaluate(appReady)
    }
  }
  // The Go adapter owns this expression and returns a serialized JSON value.
  // Verify the execution origin in the same task, including after redirects.
  const guard = url === manualURL ? 'location.href === ' + JSON.stringify(manualURL)
    : 'location.origin === ' + JSON.stringify(new URL(url).origin)
  const raw = await page.evaluate(guard + ' ? (' + script + ') : null')
  if (typeof raw !== 'string') throw Error()
  const value = JSON.parse(raw)
  if (blank) return {value}
  if (value && typeof value === 'object' &&
      (Object.hasOwn(value, 'hasBogus') || Object.hasOwn(value, 'hasGnarly') || value.ttDiagnostics === true)) {
    value.pageReady = tiktok.ready
  }
  return withState(value, tiktok)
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
