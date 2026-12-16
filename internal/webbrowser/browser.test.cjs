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

// Optional offline integration. Fulfil every request inside a fresh, offline
// browser context. No real account, platform, or persistent profile is used.
test('Chromium restores a synthetic origin after a cold start and renders only the widget', {
  skip: !process.env.MYDOUYIN_TEST_CHROMIUM,
}, async t => {
  const {chromium} = require(join(process.env.NODE_PATH, 'playwright-core'))
  const engine = await chromium.launch({
    executablePath: process.env.MYDOUYIN_TEST_CHROMIUM, chromiumSandbox:true, headless:true,
    args:['--host-resolver-rules=MAP * ~NOTFOUND'],
  })
  t.after(() => engine.close())
  const fixture = `<!doctype html><main><video></video></main>
    <div data-e2e="anchoring-engagement-vertical"><section>
      <div role="button" data-e2e="comment-icon" style="width:40px;height:40px"
        onclick="if (event.target===this) document.querySelector('output').hidden=false">
        <span style="pointer-events:none"><div>
          <button type="button" data-testid="tux-web-icon-button"><div><div>
            <svg width="24" height="24"></svg>
          </div></div></button>
        </div></span>
        <strong data-e2e="comment-count" style="pointer-events:none">7</strong>
      </div>
    </section></div>
    <output hidden data-e2e="comment-level-1">test comment</output>`
  const localBrowser = {
    async newContext(options) {
      const context = await engine.newContext({...options, offline:true})
      const makePage = context.newPage.bind(context)
      context.newPage = async () => {
        const page = await makePage()
        await page.route('**/*', route => route.fulfill({contentType:'text/html',
          body:route.request().url()===videoURL ? fixture :
            '<!doctype html><main><video></video></main><div id="captcha-container" style="width:300px;height:130px;background:navy">test</div>',
        }))
        return page
      }
      return context
    },
  }
  const coldStart = () => vm.runInNewContext(source.slice(0,source.indexOf('async function main()')) +
    '\nbrowser = localBrowser; execute', {URL, require, localBrowser})
  const base = {url:origin+'/explore', scope:'one', cookies:[auth]}
  const first = await coldStart()({...base, script:`(async () => {
    localStorage.setItem('theme','dark')
    await new Promise((resolve,reject) => {
      const open = indexedDB.open('fixture',1)
      open.onupgradeneeded = () => open.result.createObjectStore('preferences').put('dark', 'theme')
      open.onsuccess = () => { open.result.close(); resolve() }
      open.onerror = reject
    })
    return JSON.stringify(true)
  })()`})
  assert.equal(first.origins[0].indexedDB[0].name, 'fixture')
  await engine.contexts()[0].close()
  const execute = coldStart()
  const next = await execute({...base, origins:first.origins,
    script:`(async () => JSON.stringify([localStorage.getItem('theme'),(await indexedDB.databases())[0]?.name]))()`})
  assert.deepEqual(Array.from(next.value), ['dark','fixture'])
  const result = await execute({...base, verify:{action:'start'}})
  assert.equal(result.value.state, 'challenge')
  assert.match(result.value.image, /^data:image\/jpeg;base64,/)
  assert.equal((await execute({...base, verify:{action:'finish'}})).value.state, 'closed')
  await execute({...base,script:"JSON.stringify((document.querySelector('#captcha-container').remove(),true))"})
  assert.equal((await execute({...base,verify:{action:'start'}})).value.reason,'ready')
  const opened=await execute({...base,verify:{action:'open_comments',...video}})
  assert.deepEqual({...opened.value},{state:'waiting',reason:'comments_open'})
  const page=engine.contexts()[0].pages()[0]
  const inspect=vm.runInNewContext(source.slice(0,source.indexOf('async function main()')) +
    '\ninspectComments', {URL,require})
  for (const modified of [
    fixture.replace('type="button"','type="submit"'),
    fixture.replace('tux-web-icon-button','other-button'),
    fixture.replace('type="button"','disabled type="button"'),
    fixture.replace('comment-count','other-count'),
    fixture.replace('<svg','<i').replace('</svg>','</i>'),
    fixture.replace('</strong>','</strong><a href="#">link</a>'),
    fixture.replace('</strong>','</strong><button>other</button>'),
  ]) {
    await page.setContent(modified)
    assert.equal(await page.evaluate(inspect,{href:videoURL,widgets:'#captcha',action:'open'}),'comments_missing')
    assert.equal(await page.locator('output').isVisible(),false)
  }
  assert.equal((await execute({...base,verify:{action:'cancel'}})).value.state,'closed')
})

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
        context: () => context, isClosed: () => false, url: () => origin + '/explore', on() {},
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

// Isolate the worker from both the network and a real user profile. Drive
// the same execute() as the line protocol, including one-time image handles.
function rig() {
  const area = {x:300, y:90, width:400, height:350}
  const calls = [], contexts = [], captures = [], navigations = []
  const state = {widget:true, area, calls, contexts, captures, navigations, waits:[]}
  const location = {href:'about:blank'}
  const element = {
    isConnected:true, tagName:'DIV',
    matches:() => state.widget,
    contains:top => top === element,
    closest:() => state.link,
    querySelector:() => state.form,
    getBoundingClientRect:() => ({...area,left:area.x,top:area.y,right:area.x+area.width,bottom:area.y+area.height}),
    getClientRects:()=>[area],
  }
  const nestedButton = {
    getClientRects:()=>[area],
    closest:()=>state.disabledButton,
    querySelector:selector=>selector===':scope > div > div > svg' && !state.wrongFace,
  }
  const icon = {
    getClientRects:()=>state.hiddenIcon ? [] : [area],
    getBoundingClientRect:()=>({left:5,top:5,right:45,bottom:45,width:40,height:40}),
    matches:selector=>selector==='div[role="button"]' && !state.wrongRole,
    closest:selector=>selector.includes('anchoring-engagement-vertical') ? !state.unrelated : state.link,
    querySelectorAll:()=>state.form ? [{}] : state.nested ? [nestedButton] : [],
    querySelector:selector=>state.nested && (selector===':scope > strong[data-e2e="comment-count"]'
      ? !state.wrongCount : selector===':scope > span > div > button[type="button"][data-testid="tux-web-icon-button"]' && nestedButton),
    getAttribute:()=>null,
    contains:top=>top===icon,
    click() { calls.push('open'); state.onOpen?.() },
  }
  const document = {readyState:'complete', querySelector: selector => selector.includes('top-login-button')
    ? state.login ? {getClientRects:()=>[area]} : null
    : state.loading ? null : {},
    querySelectorAll(selector) {
      if (selector.includes('top-login-button')) return state.login ? [element] : []
      if (selector.includes('#captcha-container')) return state.widget ? [element] : []
      if (selector.includes('comment-input') || selector.includes('comment-level-1')) return state.comments ? [element] : []
      if (selector==='[data-e2e="comment-icon"]') return Array(state.icons ?? 1).fill(icon)
      return []
    },
    elementFromPoint:x => state.covered ? {} : x<50 ? icon : element}
  const node = {
    async boundingBox() {return {...area}},
    evaluate(fn,args) {return fn(element,args)},
    async dispose() {},
  }
  const browser = {
    async newContext(options) {
      if (options.storageState && state.incompatible) throw Error()
      const context = {
        options, routeWebSocket() {}, on() {}, close() {},
        route(_, handler) {state.route = handler},
        addCookies(values) {this.jar = values},
        cookies() {return this.jar || []},
        async storageState(options) {
          assert.equal(options.indexedDB, true)
          if (state.broken) throw Error()
          return {cookies:[auth], origins:state.storage ?? this.options.storageState?.origins ?? []}
        },
        newPage() {return page},
      }
      const main = {
        url:() => location.href,
        parentFrame:() => null,
        async $$(selector) {
          assert.ok(selector.includes('#captcha-container'))
          return state.widget ? [node] : []
        },
      }
      const page = {
        context:() => context, url:main.url, mainFrame:()=>main, frames:()=>[main],
        on(event, handler) {state[event] = handler},
        isClosed:()=>false, viewportSize:()=>({width:1280,height:720}),
        async goto(url) {
          navigations.push(url)
          if (state.offline) throw Error('private network failure')
          await state.onNavigate?.(url)
          location.href=state.redirect || url
          return {ok:()=>!state.status, status:()=>state.status || 200}
        },
        async waitForFunction() {return {dispose(){}}},
        evaluate(code, args) {
          if (args?.action==='open') state.beforeOpen?.()
          if (typeof code === 'function') return code(args)
          return vm.runInNewContext(code, {location:{origin, href:location.href}})
        },
        mouse: {
          move(x,y) {calls.push([x,y])},
          down() {calls.push('down')},
          up() {calls.push('up')},
        },
        async screenshot({clip,type}) {
          assert.equal(type,'jpeg')
          captures.push({...clip})
          if (state.coverOnCapture) state.covered=true
          return Buffer.from([255,216,255,217])
        },
      }
      state.main=main
      contexts.push(context)
      return context
    },
  }
  const execute=vm.runInNewContext(source.slice(0,source.indexOf('async function main()')) +
    '\nbrowser = mockBrowser; execute', {
    URL, document, location, mockBrowser:browser, innerHeight:720, innerWidth:1280,
    require(id) {
      assert.ok(id.startsWith('node:'))
      if (id==='node:timers/promises') return {setTimeout(ms) {
        state.waits.push(ms)
        state.onWait?.()
      }}
      return require(id)
    },
  })
  const base={url:origin+'/explore', scope:'scope-one', cookies:[auth]}
  state.eval=opts=>execute({...base,script:'JSON.stringify(true)',...opts})
  state.verify=async (action, args={}, opts={})=>(await execute({...base,verify:{action,...args},...opts})).value
  return state
}

test('restore only the supported origin for the active session and checkpoint fresh state', async () => {
  const r=rig()
  const first={origin,localStorage:[{name:'theme',value:'first'}],indexedDB:[]}
  const changed={origin,localStorage:[{name:'theme',value:'changed'}],indexedDB:[]}
  const other={origin:'https://www.tiktok.com.example',localStorage:[]}
  const origins = [other,first]
  const restored=await r.eval({origins})
  assert.equal(r.contexts.length,1)
  assert.deepEqual(JSON.parse(JSON.stringify(r.contexts[0].options.storageState)),{cookies:[],origins:[first]})
  assert.equal(restored.origins[0].localStorage[0].value,'first')
  r.storage=[changed,other]
  const latest=await r.eval({origins})
  assert.equal(r.contexts.length,1)
  assert.deepEqual(JSON.parse(JSON.stringify(latest.origins)),[changed])
  await r.eval({scope:'scope-two'})
  assert.equal(r.contexts.length,2)
  assert.equal(r.contexts[1].options.storageState,undefined)
  assert.equal((await r.eval({scope:'',cookies:[],origins})).origins,undefined)
  assert.equal(r.contexts[2].options.storageState,undefined)
})

test('oversized or broken storage never prevents use of the existing login', async () => {
  const r=rig()
  r.storage=[{origin,localStorage:[{name:'big',value:'x'.repeat(5*1024*1024)}]}]
  const result=await r.eval({origins:r.storage})
  assert.equal(result.origins,undefined)
  assert.equal(r.contexts[0].options.storageState,undefined)
  r.broken=true
  assert.equal((await r.eval()).origins,undefined)
  r.incompatible=true
  const fallback=await r.eval({scope:'scope-two',origins:[{origin,localStorage:[{name:'x',value:'old'}]}]})
  assert.equal(fallback.value,true)
  assert.equal(fallback.cookies[0].name,auth.name)
  assert.equal(fallback.origins,undefined)
  r.broken=false
  r.storage=[{origin,localStorage:[{name:'x',value:'new'}]}]
  assert.equal((await r.eval({scope:'scope-two'})).origins[0].localStorage[0].value,'new')
})

test('empty or unrelated storage does not remove a previous checkpoint', async()=>{
  const r=rig()
  for (const storage of [[], [{origin,localStorage:[],indexedDB:[]}],
    [{origin:'https://example.test',localStorage:[{name:'x',value:'elsewhere'}]}]]) {
    r.storage=storage
    assert.equal((await r.eval()).origins,undefined)
  }
})

test('only the exact authenticated following page can be read by the Go adapter',async()=>{
  const r=rig()
  const url=origin+'/following'
  for (const args of [{scope:''},{cookies:[]},{cookies:[{...auth,path:'/api'}]},
    {url:url+'/'},{url:url+'?next=other'},{url:url+'#test'},{url:origin+'/login'}]) {
    await assert.rejects(r.eval({url,...args}))
  }
  assert.equal(r.navigations.length,0)
  assert.equal((await r.eval({url})).value,true)
  assert.equal((await r.eval({url})).value,true)
  await r.eval()
  assert.deepEqual(r.navigations,[url,origin+'/explore'])
  r.redirect=origin+'/login'
  await assert.rejects(r.eval({url}))
})

test('waiting reports only bounded page signals and never includes page or request details',async()=>{
  const r=rig()
  r.widget=false
  const wait=async(action,reason,extra={})=>{
    const result=await r.verify(action)
    assert.deepEqual(JSON.parse(JSON.stringify(result)),{state:'waiting',reason,...extra})
  }
  r.offline=true
  await wait('start','network')
  r.offline=false
  r.status=429
  await wait('refresh','http_error',{httpStatus:429})
  r.status=0
  r.loading=true
  await wait('refresh','loading')
  r.requestfailed({resourceType:()=>'script'})
  await wait('refresh','network')
  const request={url:()=>'https://untrusted.example/private',resourceType:()=>'stylesheet'}
  assert.equal(await r.route({request:()=>request,abort:()=>false}),false)
  await wait('refresh','limited')
  r.loading=false
  await wait('refresh','ready')
  r.login=true
  await wait('refresh','login')
  r.redirect=origin+'/login?private'
  await wait('start','login')
  assert.equal(r.captures.length,0)
  assert.equal(r.calls.length,0)
})

test('manual verification reuses the current widget and accepts each cropped frame once',async()=>{
  const r=rig()
  await r.eval()
  let image=await r.verify('start')
  assert.deepEqual(r.navigations,[origin+'/explore'])
  assert.deepEqual(r.captures,[r.area])
  assert.equal(image.state,'challenge')
  assert.deepEqual(Object.keys(image).sort(),['frame','image','state'])
  assert.match(image.frame,/^[a-f0-9]{32}$/)
  assert.equal(image.image,'data:image/jpeg;base64,/9j/2Q==')
  const point={x:.5,y:.5}
  const first={frame:image.frame,points:[point]}
  image=await r.verify('gesture',first)
  assert.deepEqual(r.calls,[[500,265],'down','up'])
  assert.notEqual(first.frame,image.frame)
  r.calls.length=0
  image=await r.verify('gesture',first)
  assert.deepEqual(r.calls,[])
  image=await r.verify('gesture',{frame:image.frame,points:[point,{x:.75,y:.5}]})
  assert.deepEqual(r.calls,[[500,265],'down',[600,265],'up'])
  assert.equal((await r.verify('finish')).state,'closed')
  assert.equal((await r.verify('refresh')).state,'closed')
  await r.eval()
  assert.equal(r.contexts.length,1)
})

test('a late challenge stays on the original page through the cookie sync and manual start',async()=>{
  const r=rig()
  r.widget=false
  await r.eval({script:'JSON.stringify({ttDiagnostics:true,challenge:true})'})
  await r.eval({script:'JSON.stringify(null)'})
  r.onWait=()=>{ if (r.waits.length===3) r.widget=true }
  const view=await r.verify('start')
  assert.equal(view.state,'challenge')
  assert.equal(r.waits.length,3)
  assert.deepEqual(r.navigations,[origin+'/explore'])
  assert.deepEqual(r.captures,[r.area])
  assert.equal(r.contexts.length,1)
  assert.deepEqual(r.calls,[])
})

test('an absent widget never replaces a loaded document, even on explicit refresh',async()=>{
  for (const url of [origin+'/explore',origin+'/following']) {
    const r=rig()
    r.widget=false
    await r.eval({url})
    const view=await r.verify('start')
    assert.equal(view.state,'waiting')
    assert.equal(view.reason,'ready')
    assert.ok(r.waits.length>0 && r.waits.reduce((a,b)=>a+b)<=2000)
    assert.equal((await r.verify('refresh')).reason,'ready')
    assert.deepEqual(r.captures,[])
    r.onWait=()=>{ r.widget=true }
    assert.equal((await r.verify('refresh')).state,'challenge')
    assert.deepEqual(r.navigations,[url])
    assert.equal(r.contexts.length,1)
    assert.deepEqual(r.calls,[])
  }
})

const video={videoId:'1234567890123456789',author:'one.2_test'}
const videoURL=origin+'/@'+video.author+'/video/'+video.videoId

async function commentRig() {
  const r=rig()
  r.widget=false
  await r.eval()
  assert.equal((await r.verify('start')).reason,'ready')
  return r
}

test('one user request opens only that video and its own comment panel once',async()=>{
  const r=await commentRig()
  const navigate=(url,method='GET',redirected=false)=>r.route({
    request:()=>({url:()=>url,resourceType:()=>'document',isNavigationRequest:()=>true,
      frame:()=>r.main,method:()=>method,redirectedFrom:()=>redirected}),
    abort:()=>false,continue:()=>true,
  })
  const approvals=[]
  r.onNavigate=async url=>{approvals.push(await navigate(url))}
  r.onOpen=()=>{r.comments=true}
  assert.equal((await r.verify('open_comments',video)).reason,'comments_open')
  assert.deepEqual(approvals,[true])
  assert.equal((await r.verify('refresh')).reason,'comments_open')
  await r.verify('open_comments',{...video,videoId:'999'})
  assert.deepEqual(r.calls,['open'])
  assert.deepEqual(r.navigations,[origin+'/explore',videoURL])
  assert.deepEqual(r.captures,[])
  for (const dest of [videoURL,videoURL+'?test=1',videoURL+'7',origin+'/following',origin+'/explore']) {
    assert.equal(await navigate(dest),false)
  }
  assert.equal((await r.verify('finish')).state,'closed')
  assert.equal(await navigate(videoURL),false)
  await assert.rejects(r.eval({url:videoURL}))
})

test('reject invalid or unleased video destinations and never click after a redirect',async()=>{
  const r=rig()
  assert.equal((await r.verify('open_comments',video)).state,'closed')
  assert.equal(r.contexts.length,0)
  for (const fields of [{author:'n.'},{author:'@other'},{author:'a/b'},{author:'a'.repeat(33)},
    {videoId:12},{videoId:'01'},{videoId:'1'.repeat(21)},{videoId:'1?x=1'},{videoId:'1/other'},
    {url:videoURL},{frame:'123'},{points:[]}]) {
    await assert.rejects(r.verify('open_comments',{...video,...fields}))
  }
  await assert.rejects(r.verify('start',video))
  for (const redirect of [origin+'/login',videoURL+'?private',origin+'/explore',videoURL+'9']) {
    const page=await commentRig()
    page.redirect=redirect
    const result=await page.verify('open_comments',video)
    assert.equal(result.reason,redirect.endsWith('/login')?'login':'limited')
    assert.deepEqual(page.captures,[])
    assert.deepEqual(page.calls,[])
  }
})

test('manual video navigation cannot use a POST, follow a redirect or retry a failed load',async()=>{
  for (const [method,redirect] of [['POST',false],['GET',true]]) {
    const r=await commentRig()
    let allowed
    r.onNavigate=async url=>{
      allowed=await r.route({
        request:()=>({url:()=>url,resourceType:()=>'document',isNavigationRequest:()=>true,
          frame:()=>r.main,method:()=>method,redirectedFrom:()=>redirect}),
        abort:()=>false,continue:()=>true,
      })
      throw Error()
    }
    assert.equal((await r.verify('open_comments',video)).reason,'limited')
    assert.equal(allowed,false)
    await r.verify('refresh')
    await r.verify('open_comments',video)
    assert.deepEqual(r.navigations,[origin+'/explore',videoURL])
    assert.deepEqual(r.calls,[])
  }
})

test('protect a pending original challenge and only show the crop after a user opens comments',async()=>{
  const r=await commentRig()
  r.widget=true
  assert.equal((await r.verify('open_comments',video)).state,'challenge')
  assert.deepEqual(r.navigations,[origin+'/explore'])
  assert.deepEqual(r.calls,[])
  const pending=await commentRig()
  pending.widget=pending.covered=true
  assert.equal((await pending.verify('open_comments',video)).reason,'limited')
  assert.deepEqual(pending.navigations,[origin+'/explore'])
  const late=await commentRig()
  late.onOpen=()=>{late.onWait=()=>{late.widget=true}}
  assert.equal((await late.verify('open_comments',video)).state,'challenge')
  assert.deepEqual(late.captures,[late.area])
  await late.verify('refresh')
  assert.deepEqual(late.calls,['open'])
})

test('only the official nested Tux icon allows the outer comment control to be clicked',async()=>{
  const r=await commentRig()
  r.nested=true
  r.onOpen=()=>{r.comments=true}
  assert.equal((await r.verify('open_comments',video)).reason,'comments_open')
  assert.deepEqual(r.calls,['open'])
})

test('do not act on missing, ambiguous, hidden or changed buttons or a panel already open',async()=>{
  for (const opts of [{icons:0},{icons:2},{hiddenIcon:true},{wrongRole:true},{unrelated:true},
    {nested:true,disabledButton:true},{nested:true,wrongFace:true},{nested:true,wrongCount:true},
    {link:true},{form:true},{covered:true},{comments:true}]) {
    const r=await commentRig()
    Object.assign(r,opts)
    const result=await r.verify('open_comments',video)
    assert.equal(result.reason,opts.comments?'comments_open':'comments_missing')
    assert.deepEqual(r.calls,[])
  }
  const r=await commentRig()
  r.beforeOpen=()=>{r.covered=true}
  assert.equal((await r.verify('open_comments',video)).reason,'comments_missing')
  r.covered=false
  await r.verify('open_comments',video)
  await r.verify('refresh')
  assert.deepEqual(r.calls,[])
})

test('no widget, hidden target, account transition or invalid gesture cannot control the page',async()=>{
  const r=rig()
  r.widget=false
  assert.equal((await r.verify('start')).state,'waiting')
  assert.deepEqual(r.navigations,[origin+'/following'])
  assert.equal(r.captures.length,0)
  r.widget=true
  let image=await r.verify('refresh')
  const point={x:.5,y:.5}
  for (const points of [[],Array(65).fill(point), [{x:Infinity,y:0}], [{x:.4,y:-.25}], [null]]) {
    image=await r.verify('gesture',{frame:image.frame,points})
  }
  r.area.y+=2
  image=await r.verify('gesture',{frame:image.frame,points:[point]})
  r.link=true
  image=await r.verify('gesture',{frame:image.frame,points:[point]})
  r.link=false
  r.covered=true
  assert.equal((await r.verify('gesture',{frame:image.frame,points:[point]})).state,'waiting')
  r.covered=false
  r.form=true
  assert.equal((await r.verify('refresh')).state,'waiting')
  r.form=false
  r.coverOnCapture=true
  assert.equal((await r.verify('refresh')).state,'waiting')
  r.coverOnCapture=r.covered=false
  image=await r.verify('refresh')
  await r.eval()
  assert.equal((await r.verify('gesture',{frame:image.frame,points:[point]})).state,'closed')
  image=await r.verify('start')
  assert.equal((await r.verify('gesture',{frame:image.frame,points:[point]},{scope:'scope-two'})).state,'closed')
  assert.deepEqual(r.calls,[])
  await assert.rejects(r.verify('start',{},{script:'x'}))
  await assert.rejects(r.verify('start',{},{scope:''}))
  await assert.rejects(r.verify('start',{},{cookies:[]}))
})

test('normal browsing and manual views keep separate navigation limits',async()=>{
  const r=rig()
  await r.eval()
  const route=(url,frame=r.main,kind='document')=>r.route({
    request:()=>({url:()=>url,resourceType:()=>kind,isNavigationRequest:()=>kind==='document',frame:()=>frame}),
    abort:()=>false, continue:()=>true,
  })
  const child={parentFrame:()=>r.main}
  const official='https://verify.tiktok.com/captcha/'
  assert.equal(await route(official,child),false)
  assert.equal(await route(origin+'/img',r.main,'image'),false)
  await r.verify('start')
  assert.equal(await route(origin+'/following'),true)
  assert.equal(await route(official,child),true)
  assert.equal(await route(official),false)
  assert.equal(await route('https://verify.tiktok.com/login',child),false)
  assert.equal(await route('https://other.tiktok.com/verify',child),false)
  assert.equal(await route('https://www.tiktok.com.example/verify',child),false)
  assert.equal(await route(origin+'/img',r.main,'image'),true)
  assert.equal(await route(origin+'/vid',r.main,'media'),false)
  assert.equal((await r.verify('cancel')).state,'closed')
  assert.equal(await route(official,child),false)
  assert.equal(await route(origin+'/following'),false)
})
