// 'path' is a host-approved, JSON-encoded relative URL. The page does not
// receive a host bridge. Only return catalog metadata and read-only comment fields.
if (location.href === 'about:blank' || !document.body) return 'loading'
if (location.origin !== 'https://hanime1.me') return 'blocked'
const challenge = d => !!d.querySelector('#challenge-form, #challenge-running, #challenge-stage') ||
  /^(?:Just a moment|Attention Required|请稍候|請稍候)/i.test(d.title)
const links = 'a[href*="/watch?"]'
if (challenge(document)) return 'verify'
if (document.readyState === 'loading' && !document.querySelector(links)) return 'loading'
if (!document.querySelector(links) && document.querySelector('input[type=password]:not([hidden])') &&
    location.pathname !== '/') return 'verify'

let doc = document
const home = path === '/'
const comments = path.startsWith('/loadComment?') || path.startsWith('/loadReplies?')
if (!home || location.pathname !== '/' || !document.querySelector(links) || performance.now() > 30000) {
  const ctl = new AbortController()
  const timer = setTimeout(() => ctl.abort(), 8000)
  try {
    const response = await fetch(path, {mode: 'same-origin', credentials: 'same-origin',
      redirect: 'error', signal: ctl.signal, headers: comments
        ? {Accept:'application/json', 'X-Requested-With':'XMLHttpRequest'} : {Accept:'text/html'}})
    if (response.headers.get('cf-mitigated') === 'challenge') return 'verify'
    if (!response.ok) return response.status === 403 || response.status === 451 ? 'blocked' : 'failed'
    if (!comments && !response.headers.get('content-type')?.includes('text/html')) return 'failed'
    if (Number(response.headers.get('content-length')) > 8 * 1024 * 1024) return 'large'
    const html = await response.text()
    if (html.length > 8 * 1024 * 1024) return 'large'
    // Template contents stay inert: no scripts, images or frames are run.
    const template = document.createElement('template')
    if (comments) {
      const data = JSON.parse(html)
      const out = {}
      for (const key of ['comments', 'items_html', 'replies']) {
        if (typeof data?.[key] !== 'string') continue
        template.innerHTML = data[key]
        for (const el of template.content.querySelectorAll('script,style,iframe,object,embed,textarea,meta,link,button,input')) {
          if (el.tagName === 'INPUT' && ['foreign_id', 'comment-likes-sum'].includes(el.name || el.id)) continue
          el.remove()
        }
        for (const node of template.content.querySelectorAll('*')) {
          for (const attr of Array.from(node.attributes)) {
            if (!['id','class','name','value','data-comment-id','data-reportable-id','data-has-more','data-next-offset','src'].includes(attr.name) ||
              (attr.name === 'src' && node.tagName !== 'IMG') || (attr.name === 'value' && node.tagName !== 'INPUT')) node.removeAttribute(attr.name)
          }
        }
        out[key] = template.innerHTML
      }
      for (const key of ['comment_id','next_offset','has_more']) {
        if (['number','boolean','string'].includes(typeof data?.[key])) out[key] = data[key]
      }
      return JSON.stringify(out)
    }
    template.innerHTML = html
    doc = template.content
    if (challenge(doc) || /^(Just a moment|Attention Required)/i.test(doc.querySelector('title')?.textContent || '')) return 'verify'
  } catch {
    return 'failed'
  } finally {
    clearTimeout(timer)
  }
}
const escape = s => String(s || '').replace(/&/g,'&amp;').replace(/"/g,'&quot;').replace(/</g,'&lt;').replace(/>/g,'&gt;')
const field = (e,k) => escape(e?.getAttribute(k))
const text = (e,n=300) => escape(e?.textContent?.trim().slice(0,n))
const out = ['<html>']
const user = doc.querySelector('a#user-modal-trigger')
if (user) {
  out.push('<a id="user-modal-trigger" href="'+field(user,'href')+'"></a>',
    '<div id="user-modal-name">'+text(doc.querySelector('#user-modal-name'),80)+'</div>')
}
if (path.startsWith('/watch?')) {
  for (const meta of doc.querySelectorAll('meta[property="og:title"],meta[property="og:image"],meta[property="og:description"]'))
    out.push('<meta property="'+field(meta,'property')+'" content="'+field(meta,'content')+'">')
  out.push('<title>'+text(doc.querySelector('title'))+'</title>',
    '<div id="shareBtn-title">'+text(doc.querySelector('#shareBtn-title'))+'</div>',
    '<div class="video-caption-text">'+text(doc.querySelector('.video-caption-text'),3000)+'</div>')
  const v = doc.querySelector('video#player')
  out.push('<div id="player-div-wrapper"><video id="player" poster="'+field(v,'poster')+'">')
  const sources = [...doc.querySelectorAll('video#player[src],video#player source[src]')]
  for (const s of sources.slice(0,30)) {
    out.push('<source src="'+field(s,'src')+'" type="'+field(s,'type')+'" size="'+(field(s,'size') || field(s,'label'))+'">')
  }
  if (!sources.length) {
    const wrapper = doc.querySelector('#player-div-wrapper')
    const literal = wrapper?.innerHTML.slice(0,24000).match(/\bconst\s+source\s*=\s*["'](https:[^"']{1,8192})["']\s*;/)
    if (literal) out.push('<source src="'+escape(literal[1].replace(/\\\//g,'/'))+'">')
  }
  out.push('</video></div>')
} else {
  const seen = new Set()
  for (const a of doc.querySelectorAll(links)) {
    const href = a.getAttribute('href')
    const block = a.closest('.horizontal-card') || a
    const img = block.querySelector('img')
    const title = block.querySelector('.home-rows-videos-title, .video-title, .title')
    const label = text(title) || field(img,'alt') || field(a,'title') || text(a)
    if (!label || !href || seen.has(href)) continue
    seen.add(href)
    const duration = block.textContent.match(/\b\d{1,3}:\d{2}(?::\d{2})?\b/)?.[0] || ''
    out.push('<a href="'+escape(href)+'" title="'+label+'"><img data-src="'+(field(img,'data-src') || field(img,'data-original'))+'" src="'+field(img,'src')+'">'+duration+'</a>')
    if (seen.size >= 200) break
  }
  for (const a of doc.querySelectorAll('a[href*="/search?"][href*="page="]')) out.push('<a href="'+field(a,'href')+'"></a>')
  if (doc.querySelector('.content-padding-new,.home-rows-videos-wrapper') || /沒有(?:找到|符合)|查無|找不到|no results/i.test(doc.textContent || '')) out.push('<div class="content-padding-new"></div>')
}
out.push('</html>')
return out.join('')
