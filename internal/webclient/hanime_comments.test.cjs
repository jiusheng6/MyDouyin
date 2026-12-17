const test = require('node:test')
const assert = require('node:assert/strict')
const player = import('./static/player.js')
const next = () => new Promise(setImmediate)

class Element extends EventTarget {
  classList = {toggle() {}}
  constructor(tag) { super(); this.tag = tag; this.children = [] }
  setAttribute(k, v) { this[k] = k === 'hidden' || v }
  removeAttribute(k) { delete this[k] }
  play() {}
  pause() {}
  load() {}
  append(...items) { this.children.push(...items) }
  prepend(...items) { this.children.unshift(...items) }
  replaceChildren(...items) { this.children = items }
  get childElementCount() { return this.children.filter(c => c instanceof Element).length }
  set textContent(value) { this.replaceChildren(value) }
  get textContent() { return this.children.map(c => c instanceof Element ? c.textContent : c).join('') }
  get elements() { return [this, ...this.children.flatMap(c => c instanceof Element ? c.elements : [])] }
  button(label) { return this.elements.find(c => c.tag === 'button' && !c.hidden && c.textContent === label) }
  async click() { this.dispatchEvent(new Event('click')); await next() }
}

test('HAnime1 can read comments when playback is unavailable', async t => {
  const {openItem} = await player
  const scope = new AbortController()
  global.document = Object.assign(new EventTarget(), {createElement: tag => new Element(tag)})
  t.after(() => { scope.abort(); delete global.document })
  const card = {source:'hanime', id:'77', title:'测试视频'}
  let requests = 0
  t.mock.method(global, 'fetch', async path => {
    const u = new URL(path, 'https://example.org')
    if (u.pathname.endsWith('/detail')) return Response.json({card})
    if (u.pathname === '/api/v1/play') return Response.json({error:'播放失败'}, {status:503})
    assert.equal(u.pathname, '/api/v1/modes/hanime/comments')
    assert.equal(u.searchParams.get('id'), card.id)
    requests++
    return Response.json({items:[{id:'12', text:'评论内容'}]})
  })
  const root = new Element('section')
  await openItem(root, card, scope.signal)
  await next()
  assert.match(root.textContent, /评论内容/)
  await root.button('重试').click()
  assert.equal(requests, 1)
})

for (const source of ['hanime', 'hanime_remote']) {
  test(source + ' reads comments, replies and more pages without exposing a composer', async t => {
    const {openItem} = await player
    const scope = new AbortController()
    global.document = Object.assign(new EventTarget(), {createElement: tag => new Element(tag)})
    t.after(() => { scope.abort(); delete global.document })
    const calls = []
    const card = {source, id:'77', title:'测试视频'}
    const qualities = []
    t.mock.method(global, 'fetch', async (path, opts) => {
      const u = new URL(path, 'https://example.org')
      if (u.pathname.endsWith('/detail')) return Response.json({card})
      if (opts.method === 'DELETE') return new Response(null, {status:204})
      if (u.pathname === '/api/v1/play') {
        qualities.push(JSON.parse(opts.body).quality)
        return Response.json({...card, sessionId:'test', streamUrl:'/media/test', qualities:[{id:'720p'}, {id:'480p'}]})
      }
      const q = u.searchParams
      calls.push([opts.method || 'GET', u.pathname, q.get('id'), q.get('replyId'), q.get('cursor')])
      if (q.get('replyId')) return Response.json({items: [{id:'13', replyTo:'A', text:'回复正文'}]})
      if (q.get('cursor')) return Response.json({items: [{id:'14', text:'第二页'}]})
      return Response.json({canPost:true, nextCursor:'2+3', items:[
        {id:'12', author:'A', text:'<b>原文</b>', replyCount:1, likeCount:5, avatar:'https://example.org/a.jpg'},
      ]})
    })
    const root = new Element('section')
    await openItem(root, card, scope.signal)
    await next()
    assert.match(root.textContent, /<b>原文<\/b>/)
    assert.ok(!root.elements.some(c => ['form','textarea','img','b'].includes(c.tag)))
    assert.doesNotMatch(root.textContent, /点赞|发布|TikTok/)
    await root.button('查看回复 · 1').click()
    const quality = root.elements.find(c => c.tag === 'select')
    quality.value = '480p'
    quality.dispatchEvent(new Event('change'))
    await next()
    assert.deepEqual(qualities, [undefined, '480p'])
    await root.button('加载更多评论').click()
    assert.match(root.textContent, /回复 A · 回复正文.*第二页/)
    assert.ok(!root.button('加载更多评论'))
    const endpoint = '/api/v1/modes/' + source + '/comments'
    assert.deepEqual(calls, [
      ['GET',endpoint,'77',null,''], ['GET',endpoint,'77','12',''], ['GET',endpoint,'77',null,'2+3'],
    ])
  })
}
