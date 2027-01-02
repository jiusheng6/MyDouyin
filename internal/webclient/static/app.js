import {api, back, button, el, explain, image, toast} from './ui.js'
import {openComicSources} from './comic.js'
import {setTranscode} from './media.js'
import {openItem, interactionButtons, pandaGateLabel, pandaProfileButton} from './player.js'
import {pandaSaveButton} from './panda-save.js'
import {accounts, settings} from './settings.js'
import {tiktokVerificationButton} from './tiktok-verify.js'
import {platformNavigation} from './platforms.js'

import {isHanime, hanimeRoute, hanimeLink, hanimeLabel, hanimeOption, routeControl} from './hanime.js'

const platforms = document.querySelector('#platforms')
const scope = document.querySelector('#scope')
const query = document.querySelector('#query')
const suggest = document.querySelector('#suggest')
const modes = new Map()
const params = data => new URLSearchParams(data).toString()
const feedLink = (mode, channel = '', filter = {}) => '#feed?' + params({mode, channel, filter: params(filter)})
const hanimeFeedLink = (mode, args) => feedLink(mode, args.get('channel') || 'home', new URLSearchParams(args.get('filter') || ''))
const searchLink = (mode, q, filter = {}) => {
  const clean = {}
  for (const [k, v] of Object.entries(filter)) if (v) clean[k] = v
  const f = params(clean)
  return '#search?' + params(f ? {mode, q, filter: f} : {mode, q})
}
const label = mode => modes.get(mode)?.label || mode
const pandaTabs = new Map([['rec_pandalive','推荐'], ['adult_pandalive','仅看 19+'], ['following_pandalive','官网关注'], ['pandalive','本地订阅']])
const pandaHome = feedLink('live', 'rec_pandalive')
const pandaRoom = item => item.source === 'live' && item.id?.startsWith('pandalive:')
let page, previous, showPlatforms, hanimeEntry

const preferences = document.documentElement.dataset
preferences.theme = localStorage.theme || (matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light')
document.querySelector('#theme').onclick = () => {
  localStorage.theme = preferences.theme = preferences.theme === 'dark' ? 'light' : 'dark'
}

let suggestTimer, suggestRequest
// Only pass the public item ID to the server. Never send tracking parameters
// from a pasted share link to a suggestion API or another search provider.
function videoLink(text) {
  if (scope.value === 'tiktok' && /^\d{15,22}$/.test(text)) return {mode:'tiktok', id:text}
  let url
  try { url = new URL(text) } catch { return }
  if (!/^https?:$/.test(url.protocol)) return
  const work = hanimeLink(url, hanimeRoute(modes, isHanime(scope.value) ? scope.value : localStorage.hanimeRoute))
  if (work) return work
  const host = url.hostname.replace(/^(www|m)\./, '')
  if (host === 'pandalive.co.kr') {
    const id = url.pathname.match(/^\/play\/([a-zA-Z0-9_-]{1,64})\/?$/)?.[1]
    if (id) return {mode:'live', id:'pandalive:' + id}
  }
  if (host === 'tiktok.com') {
    const id = url.pathname.match(/^\/@[^/]+\/video\/(\d{15,22})\/?$/)?.[1]
    if (id) return {mode:'tiktok', id}
  }
  let id
  if (host === 'youtu.be') id = url.pathname.slice(1)
  if (host === 'youtube.com') id = url.pathname === '/watch' ? url.searchParams.get('v') :
    url.pathname.match(/^\/(?:shorts|live|embed)\/([^/]+)\/?$/)?.[1]
  if (/^[\w-]{11}$/.test(id || '')) return {mode:'youtube', id}
}

function suggestions() {
  clearTimeout(suggestTimer)
  suggestRequest?.abort()
  suggest.replaceChildren()
  if (isHanime(scope.value) || scope.value === 'pandalive' || /^https?:\/\//i.test(query.value.trim()) || videoLink(query.value.trim())) return
  suggestTimer = setTimeout(async () => {
    suggestRequest = new AbortController()
    const q = query.value.trim()
    try {
      const result = await api('/search/suggest?' + params({mode: scope.value, q}), {signal: suggestRequest.signal})
      const options = q ? result.suggestions : [...result.recent, ...result.hot]
      suggest.replaceChildren(...[...new Set(options)].slice(0, 12).map(value => el('option', {value})))
    } catch { /* 搜索建议不可用时仍允许直接搜索 */ }
  }, 250)
}
const defaultHint = query.placeholder
function searchHint() {
  query.placeholder = scope.value === 'pandalive' ? '搜 PandaLive 主播 ID、昵称或标题' : defaultHint
}
query.oninput = query.onfocus = suggestions
scope.onchange = () => { searchHint(); suggestions() }
document.querySelector('#search').onsubmit = event => {
  event.preventDefault()
  const q = query.value.trim()
  if (!q) return
  query.blur()
  const video = videoLink(q)
  if (video) {
    location.hash = 'item?' + params(video)
    return
  }
  if (scope.value === 'pandalive') {
    location.hash = feedLink('live', 'rec_pandalive', {q})
  } else location.hash = 'search?' + params({mode: scope.value, q})
}

function status(text) {
  return el('p', {class: 'muted status', role: 'status'}, text)
}

function failure(error, up) {
  return el('div', {class: 'panel problem', role: 'alert'}, el('p', {}, error.message),
    el('div', {class: 'row'}, up && button('返回', up), button('重试', () => render(), 'primary'),
      el('a', {href: '#accounts'}, '管理账号'), el('a', {href: '#settings'}, '打开设置')))
}

function duration(sec) {
  return Math.floor(sec / 60) + ':' + String(sec % 60).padStart(2, '0')
}

function card(item, remove, rank) {
  const {source, id, title, cover, extra, progressSec, durationSec} = item
  let href = '#item?' + params({mode: source, id})
  if (extra?.kind === 'user' || /^(user|author):/.test(id)) {
    href = feedLink(source, 'author:' + (item.authorId || id.slice(id.indexOf(':') + 1)))
  } else if (source === 'tvbox' && extra?.folder) {
    href = feedLink(source, 'library', {site: extra.siteKey, folder: extra.vodId})
  } else if (source === 'tvbox' && extra?.isDir) {
    href = '#disk?' + params({mode: source, sourceId: extra.sourceId, path: extra.path || ''})
  }
  const panda = pandaRoom(item)
  const offline = panda && extra?.state === 'offline'
  const gate = panda && !offline && !extra?.locked && pandaGateLabel(extra)
  const caption = panda ? offline ? '未开播' : extra?.locked ? '需验证' : gate || '直播中'
    : item.isLive ? (item.badge || '直播') : item.badge || (durationSec > 0 ? duration(durationSec) : item.score)
  const vertical = ['2:3', '3:4', '9:16'].includes(item.aspect)
  const creator = source === 'tiktok' && extra?.kind === 'user'
  const media = el('div', {class: 'cover' + (vertical ? ' portrait' : creator ? ' creator' : '')},
    el('span', {class: 'placeholder'}, extra?.isDir ? '文件夹' : label(source)),
    cover && el('img', {src: image(cover, source), loading: 'lazy', alt: '', onerror: e => e.target.remove()}),
    rank && el('span', {class: 'badge ha-rank' + (rank <= 3 ? ' leading' : ''), 'aria-label': '第 ' + rank + ' 名'}, String(rank)),
    panda && extra?.isAdult && el('span', {class: 'badge age'}, '19+'),
    caption && el('span', {class: gate ? 'badge panda-gate' + (extra.pandaReplay || extra.pandaReplayHint ? ' replay' : '') : item.isLive && !offline ? 'badge live' : 'badge'}, caption),
    progressSec > 0 && durationSec > 0 && el('progress', {value: progressSec, max: durationSec, 'aria-label': '播放进度'}))
  if (panda && extra?.locked) href = '#accounts'
  const link = el('a', {href, title, onclick(event) {
    if (!href.startsWith('#item?') || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return
    event.preventDefault()
    history.pushState({item, fromApp: true}, '', href)
    render()
  }}, media, el('strong', {}, title || item.author || id))
  const profile = panda && !extra?.locked && pandaProfileButton(item, () => link.click())
  const meta = remove ? [label(source), progressSec > 0 ? `已看 ${duration(progressSec)}` : item.subtitle,
    item.watchedAt && new Date(item.watchedAt).toLocaleDateString()] : [creator || profile ? '' : item.author, item.subtitle]
  if (panda && extra?.roomId && !extra.locked) meta.unshift('#' + extra.roomId)
  if (panda && extra?.online > 0) meta.push(Number(extra.online).toLocaleString() + ' 人')
  return el('article', {class: 'tile'}, link, el('div', {class: 'meta'},
    profile,
    el('span', {}, [...new Set(meta.filter(Boolean))].join(' · ')),
    profile && pandaSaveButton(item, page.controller.signal), remove && button('删除', remove)))
}

function grid(items, firstRank) {
  const portrait = items.every(i => ['2:3', '3:4', '9:16'].includes(i.aspect))
  return el('div', {class: portrait ? 'tiles books' : 'tiles'},
    items.map((item, index) => card(item, null, firstRank && firstRank + index)))
}

function moreButton(root, load, signal) {
  const more = button('加载更多', async () => {
    more.disabled = true
    try {
      await load()
      more.remove()
    } catch (err) {
      if (!signal.aborted) toast(err.message)
      more.disabled = false
    }
  }, 'more')
  root.append(more)
}

function filters(groups, mode, channel, current) {
  const row = el('div', {class: 'row filters'})
  for (const group of groups) {
    if (!group.options?.length) continue
    if (isHanime(mode) && channel === 'ranking' && group.key === 'sort') {
      const active = group.options.find(o => o.value === current.sort) || group.options[0]
      row.append(el('nav', {class:'ha-route', 'aria-label':'榜单周期'}, group.options.map(o =>
        el('a', {href:feedLink(mode, channel, {sort:o.value}), 'aria-current':active === o ? 'page' : null}, o.label))))
      continue
    }
    const hasCurrent = Object.prototype.hasOwnProperty.call(current, group.key)
    const rawVal = hasCurrent ? current[group.key] : undefined
    const matched = rawVal !== undefined && (rawVal !== '' || group.options.some(o => o.value === ''))
      ? group.options.find(o => o.value === rawVal)
      : undefined
    const activeVal = matched ? matched.value : group.options[0].value
    const select = el('select', {'aria-label': group.label}, group.options.map(o =>
      el('option', {value: o.value, selected: o.value === activeVal}, o.label)))
    select.value = activeVal
    select.onchange = () => {
      const next = {...current, [group.key]: select.value}
      if (group.key === 'site') {
        location.hash = feedLink(mode, channel, {site: select.value})
      } else if (group.key === 'source') {
        delete next.tab
        delete next.category
        delete next.param
        for (const key of Object.keys(next)) {
          if (key.startsWith('opt')) delete next[key]
        }
        location.hash = feedLink(mode, channel, next)
      } else if (group.key === 'category') {
        delete next.param
        for (const key of Object.keys(next)) {
          if (key.startsWith('opt')) delete next[key]
        }
        location.hash = feedLink(mode, channel, next)
      } else if (group.key === 'type') {
        location.hash = feedLink(mode, channel, {site: next.site || '', type: select.value})
      } else {
        location.hash = feedLink(mode, channel, next)
      }
    }
    row.append(el('label', {}, group.label, select))
  }
  return row
}

function followingProblem(error, needLogin, retryPage) {
  const action = button(retryPage ? '重试本页' : '重新加载', async () => {
    if (!retryPage) return render()
    action.disabled = true
    action.textContent = '正在重试…'
    try { await retryPage() } finally { problem.remove() }
  }, 'primary')
  const empty = error.code === 'tiktok_empty_response'
  const message = needLogin ? '请先在 Windows 客户端授权当前服务器使用你的 TikTok 账号。' :
    empty ? 'TikTok 暂未返回关注数据，请稍后重新加载。没有明确的验证提示时，无需反复验证。' :
    !error.code ? '暂时无法从服务器读取关注数据，请检查网络后重试。' : error.message
  const problem = el('div', {class:'panel problem', role:'alert'},
    el('p', {}, message),
    empty && el('details', {class:'muted'}, el('summary', {}, '查看请求详情'), el('p', {}, error.message)),
    el('div', {class:'row'},
      needLogin ? el('a', {href:'#accounts?mode=tiktok'}, '查看授权步骤') : action,
      el('a', {href:'https://www.tiktok.com/following',target:'_blank',rel:'noopener noreferrer'}, '在官网查看关注')))
  return problem
}

async function discover(root, mode, args, signal) {
  const panda = mode === 'live' && pandaTabs.has(args.get('channel'))
  localStorage.platform = panda ? 'pandalive' : mode
  if (isHanime(mode) || isHanime(scope.value) || panda || ['youtube','tiktok'].includes(mode) || ['pandalive','youtube','tiktok'].includes(scope.value)) {
    clearTimeout(suggestTimer)
    suggestRequest?.abort()
    suggest.replaceChildren()
    scope.value = panda ? 'pandalive' : isHanime(mode) || ['youtube','tiktok'].includes(mode) ? mode : 'all'
    searchHint()
    query.value = panda ? new URLSearchParams(args.get('filter') || '').get('q') || '' : ''
  }
  const path = '/modes/' + encodeURIComponent(mode)
  const hasComicSources = Boolean(modes.get(mode)?.capabilities?.includes('comic_sources'))
  const openSources = () => { location.hash = 'comic-sources?' + params({mode}) }
  const following = mode === 'tiktok' && ['following','following_users'].includes(args.get('channel'))
  const account = mode === 'tiktok' && el('a', {href:'#accounts?mode=tiktok'}, 'TikTok 账号')
  const verify = following && tiktokVerificationButton(signal, render, '')
  function showAccess(signedIn) {
    modes.get(mode).signedIn = signedIn
    verify.hidden = !signedIn
    account.textContent = signedIn ? 'TikTok 账号' : '授权 TikTok'
  }
  if (following) showAccess(modes.get(mode).signedIn)
  root.append(el('div', {class: 'heading row'}, el('h1', {}, panda ? 'PandaLive' : label(mode)),
    following ? el('div', {class:'row'}, account, verify) : account,
    hasComicSources && button('漫源管理', openSources),
    button('刷新', () => render(), 'refresh')))
  if (isHanime(mode)) {
    root.append(routeControl(el,modes,mode,id => hanimeFeedLink(id, args)))
  }
  const {channels} = await api(path + '/channels', {signal})
  const channel = args.get('channel') || channels?.[0]?.id
  if (!channel) {
    root.append(status('暂无频道，请尝试搜索'))
    if (hasComicSources) root.append(el('div', {class: 'row empty-actions'}, button('漫源管理', openSources, 'primary')))
    return
  }
  let firstRank = isHanime(mode) && channel === 'ranking' ? 1 : undefined
  const filter = args.get('filter') || ''
  const keyword = new URLSearchParams(filter).get('q')
  // The server lists no channel for its own subscriptions, though it serves them.
  const tabs = panda ? [...pandaTabs].filter(([id]) => id === 'pandalive' || channels.some(ch => ch.id === id)).map(([id,title]) => ({id,title}))
    : channels.filter(ch => mode !== 'live' || !pandaTabs.has(ch.id))
  root.append(el('nav', {class: 'tabs', 'aria-label': '频道'}, tabs.map(ch =>
    el('a', {href: ch.kind === 'sources' ? (hasComicSources ? '#comic-sources?' + params({mode}) : '#settings') : feedLink(mode, ch.id, panda && keyword && ch.id === 'adult_pandalive' ? {q:keyword} : {}), class: ch.id === channel ? 'active' : ''}, ch.title))))
  root.querySelector('.tabs .active')?.scrollIntoView({block:'nearest',inline:'nearest'})
  const notice = following && el('p', {class:'panel',role:'status',hidden:true})
  if (notice) root.append(notice)
  if (panda && keyword) root.append(el('p', {class:'row'}, '搜索「' + keyword + '」', el('a', {href:feedLink(mode,channel),class:'muted'}, '清除')))
  const loading = status('正在加载…')
  root.append(loading)
  async function load(cursor = '') {
    const getPage = () => api(path + '/feed?' + params({channel, filter, cursor}), {signal})
    let result
    try {
      result = await getPage()
    } catch (err) {
      if (following) {
        if (signal.aborted) return
        const needLogin = err.code === 'need_login' || err.status === 401
        if (needLogin) showAccess(false)
        else if (verify.hidden) {
          // The desktop can grant access after this tab fetched /modes.
          // A failed content read alone cannot tell us if access was granted.
          api('/auth/status', {signal}).then(status => {
            if (!signal.aborted && status.modes?.tiktok?.signedIn) showAccess(true)
          }).catch(() => {}) // Keep the original read error and the account link.
        }
        const retryPage = cursor && err.code !== 'cursor_expired' && (() => load(cursor))
        root.append(followingProblem(err, needLogin, retryPage))
        return
      }
      if (mode !== 'tiktok' || channel !== 'foryou' || cursor || err.code !== 'upstream' || err.status !== 502) throw err
      loading.textContent = 'TikTok 首次加载失败，正在重试…'
      await new Promise(resolve => setTimeout(resolve, 1800))
      if (signal.aborted) return
      result = await getPage()
    }
    if (following) {
      if (signal.aborted) return
      showAccess(true)
      if (typeof result.notice === 'string' && result.notice.trim()) {
        notice.textContent = result.notice
        notice.hidden = false
      }
    }
    if (!cursor && result.filters?.length) {
      root.append(filters(result.filters, mode, channel, Object.fromEntries(new URLSearchParams(filter))))
    }
    if (result.hero && !cursor) {
      const hero = result.hero
      if (mode === 'tiktok' && channel.startsWith('author:')) {
        root.append(el('div', {class:'row'}, el('h2', {}, hero.title),
          ...interactionButtons(hero, hero.extra || {}, signal),
          hero.extra?.handle && el('a', {href:'https://www.tiktok.com/@'+encodeURIComponent(hero.extra.handle),target:'_blank',rel:'noopener noreferrer'}, '作者官网主页')),
          el('p', {class:'muted'}, hero.subtitle))
      } else if (channel.startsWith('author:')) root.append(el('h2', {}, hero.title), el('p', {class: 'muted'}, hero.subtitle))
      else if (!result.items?.some(i => i.id === hero.id)) root.append(grid([hero]))
    }
    const shelfIds = new Set()
    for (const shelf of result.shelves || []) {
      if (shelf.items?.length) {
        for (const item of shelf.items) if (item?.id) shelfIds.add(item.id)
        root.append(el('h2', {}, shelf.title), grid(shelf.items))
      }
    }
    const extraItems = (result.items || []).filter(i => !i?.id || !shelfIds.has(i.id))
    if (extraItems.length) {
      root.append(grid(extraItems, firstRank))
      if (firstRank) firstRank += extraItems.length
    }
    if (result.hasMore && result.nextCursor) moreButton(root, () => load(result.nextCursor), signal)
    if (result.itemsError && !(result.hasMore && result.nextCursor)) root.append(status(result.itemsError.message))
    else if (!root.querySelector('.tile')) {
      const hint = channel === 'following_pandalive' ? '官网关注里还没有主播' :
        channel === 'pandalive' ? '暂无本地订阅，可在直播间添加' :
        panda ? '暂无符合条件的直播间' :
        mode === 'tiktok' && channel === 'foryou' ? 'TikTok 没有返回推荐。可搜索关键词、粘贴完整作品链接或视频 ID，也可试试直播频道。' :
        mode === 'tiktok' && channel === 'following_users' ? 'TikTok 暂未返回关注的作者' :
        mode === 'tiktok' && channel === 'following' ? '暂时没有新的关注作品' :
        hasComicSources ? '这里还没有内容，请先添加漫画源或试试其他频道' : '这里还没有内容，试试其他频道或搜索'
      root.append(status(hint))
      if (hasComicSources) root.append(el('div', {class: 'row empty-actions'}, button('漫源管理', openSources, 'primary')))
      if (mode === 'live' && channel !== 'rec_pandalive') root.append(el('a', {href:pandaHome,class:'more panda-link'},'查看 PandaLive 推荐'))
    } else root.querySelector('.status')?.remove()
  }
  try { await load() } finally { loading.remove() }
}

async function disk(root, args, signal) {
  const sourceId = args.get('sourceId'), path = args.get('path')
  root.append(button('返回', () => history.back()), el('h1', {}, path || '网盘'))
  const {entries} = await api('/tvbox/disk/list?' + params({sourceId, path}), {signal})
  root.append(entries.length ? grid(entries.map(e => ({...e, source: 'tvbox', title: e.name, extra: {sourceId, path: e.path, isDir: e.isDir}}))) : status('空目录'))
}

function searchFilters(groups, mode, q, current) {
  const row = el('div', {class: 'row filters'})
  for (const group of groups) {
    if (!group.options?.length) continue
    const hasCurrent = Object.prototype.hasOwnProperty.call(current, group.key)
    const rawVal = hasCurrent ? current[group.key] : undefined
    const matched = rawVal !== undefined && (rawVal !== '' || group.options.some(o => o.value === ''))
      ? group.options.find(o => o.value === rawVal)
      : undefined
    const activeVal = matched ? matched.value : group.options[0].value
    const select = el('select', {'aria-label': group.label}, group.options.map(o =>
      el('option', {value: o.value, selected: o.value === activeVal}, o.label)))
    select.value = activeVal
    select.onchange = () => {
      location.hash = searchLink(mode, q, {...current, [group.key]: select.value})
    }
    row.append(el('label', {}, group.label, select))
  }
  return row
}

async function search(root, mode, q, filter, signal) {
  query.value = q
  scope.value = mode
  searchHint()
  root.append(el('h1', {}, `“${q}” 的搜索结果`))
  if (isHanime(mode)) {
    root.append(routeControl(el,modes,mode,id => '#search?'+params({mode:id,q})))
  }
  const loading = status('搜索中…')
  root.append(loading)
  const currentFilter = Object.fromEntries(new URLSearchParams(filter))
  async function load(cursor = '') {
    const queryParams = filter ? {q, mode, filter, cursor} : {q, mode, cursor}
    const {sections} = await api('/search?' + params(queryParams), {signal})
    if (!cursor && mode !== 'all') {
      const groups = sections.find(s => s.filters?.length)?.filters
      if (groups?.length) root.append(searchFilters(groups, mode, q, currentFilter))
    }
    for (const section of sections) {
      if (!section.items?.length && !section.error) continue
      const heading = el('h2', {class: 'row'}, section.label || label(section.source))
      if (mode === 'all') heading.append(el('a', {href: '#search?' + params({q, mode: section.source})}, '单独搜索'))
      root.append(heading)
      if (section.error) root.append(el('p', {class: 'muted'}, explain(section.errorCode, section.error)))
      if (section.items?.length) root.append(grid(section.items))
    }
    const next = sections.find(s => s.nextCursor)?.nextCursor
    if (mode !== 'all' && next) moreButton(root, () => load(next), signal)
    if (!root.querySelector('.tile')) root.append(status('没有找到匹配内容'))
  }
  try { await load() } finally { loading.remove() }
}

async function watchHistory(root, signal) {
  const list = el('div', {class: 'tiles'})
  const clear = button('清空历史', async () => {
    if (!confirm('清空此服务上所有平台的本地观看历史？')) return
    try {
      await api('/hub/history', {method: 'DELETE', signal})
      render()
    } catch (e) { if (!signal.aborted) toast(e.message) }
  })
  const loading = status('正在读取历史…')
  root.append(el('div', {class: 'heading row'}, el('h1', {}, '观看历史'), clear), list, loading)
  async function load(limit) {
    const {items} = await api('/hub/history?' + params({limit}), {signal})
    list.replaceChildren(...items.map(item => card(item, async () => {
      if (!confirm(`从历史中删除「${item.title}」？`)) return
      try {
        await api('/hub/history?' + params({source: item.source, id: item.id}), {method: 'DELETE', signal})
        render()
      } catch (e) { if (!signal.aborted) toast(e.message) }
    })))
    if (!items.length) root.append(status('暂无观看历史'))
    if (items.length === limit) moreButton(root, () => load(limit + 60), signal)
    clear.disabled = !items.length
  }
  try { await load(60) } finally { loading.remove() }
}

// Keep one feed DOM while an item is open. Returning restores paged results
// without replaying cursors that some platforms invalidate after a request.
async function render() {
  const [view, raw] = location.hash.slice(1).split('?')
  const args = new URLSearchParams(raw)
  let mode = args.get('mode') || localStorage.platform || (modes.has('live') ? 'pandalive' : 'bili')
  if (mode === 'pandalive') {
    mode = 'live'
    args.set('channel','rec_pandalive')
  }
  const unavailable = isHanime(mode) && !modes.has(mode)
  const selected = modes.has(mode) ? mode : modes.keys().next().value
  const feed = !['accounts', 'settings', 'history', 'search', 'item', 'disk', 'comic-sources'].includes(view)
  if (view === 'item' && page?.cacheable) {
    previous = page
    previous.y = scrollY
  } else page?.controller.abort()
  const restore = previous && previous.hash === location.hash
  if (!restore && view !== 'item') previous?.controller.abort()
  page = restore ? previous : {hash: location.hash, root: el('main', {tabindex: -1}), controller: new AbortController(), cacheable: feed || view === 'search' || view === 'disk'}
  if (view !== 'item') previous = null
  const {root, controller: {signal}} = page
  document.querySelector('main').replaceWith(root)
  const navMode = selected === 'live' && (pandaTabs.has(args.get('channel')) || args.get('id')?.startsWith('pandalive:')) ? 'pandalive' : selected
  const activePlatform = !unavailable && (feed || view === 'item' || view === 'disk' || view === 'comic-sources' || (view === 'search' && modes.has(mode)))
  if (activePlatform && isHanime(navMode)) {
    localStorage.hanimeRoute = navMode
    hanimeEntry.id = navMode
    hanimeEntry.href = feedLink(navMode)
  }
  showPlatforms(activePlatform ? navMode : null)
  for (const link of document.querySelectorAll('.tools a')) {
    const active = link.hash === '#' + view
    link.classList.toggle('active', active)
    if (active) link.setAttribute('aria-current', 'page')
    else link.removeAttribute('aria-current')
  }
  root.focus({preventScroll: true})
  window.scrollTo(0, page.y || 0)
  if (unavailable) {
    const other = hanimeRoute(modes)
    root.append(status('当前站点未启用 HAnime1 的'+hanimeLabel(mode)+'线路。'),
      other ? el('a',{class:'more', href:hanimeFeedLink(other, args)}, '切换到'+hanimeLabel(other)) : '')
    return
  }
  if (restore) return
  try {
    switch (view) {
      case 'settings': return await settings(root, [...modes.values()], signal, args.get('section'))
      case 'accounts': return await accounts(root, [...modes.values()], signal, args.get('mode'))
      case 'history': return await watchHistory(root, signal)
      case 'search': return await search(root, mode, args.get('q'), args.get('filter') || '', signal)
      case 'disk': return await disk(root, args, signal)
      case 'comic-sources': return await openComicSources(root, selected, signal)
      case 'item': {
        const item = history.state?.item || {source: selected, id: args.get('id')}
        return await openItem(root, item, signal, modes.get(item.source))
      }
      default: return await discover(root, selected, args, signal)
    }
  } catch (e) {
    // A filter that fails, such as 片库's site or category, goes back to its
    // channel unfiltered: a page of its own, even with no history (#1234).
    const up = view === 'item' ? back : feed && args.get('filter') && (() => { location.hash = feedLink(selected, args.get('channel') || '') })
    if (!signal.aborted) root.append(failure(e, up))
  }
}

async function start() {
  const [session,result] = await Promise.all([fetch('/session').then(r => r.json()), api('/modes')])
  setTranscode(session.transcode)
  const entries = []
  if (result.modes.some(m=>m.id === 'live')) {
    entries.push({id:'pandalive', label:'PandaLive', href:pandaHome, src:'/icons/pandalive.png'})
    scope.append(el('option',{value:'pandalive'},'PandaLive'))
  }
  const currentHA = hanimeRoute(new Set(result.modes.map(m=>m.id)),localStorage.hanimeRoute)
  const rank = id => ({youtube:1,tiktok:2,tvbox:3,hanime:4,hanime_remote:4})[id] || 5
  for (const mode of result.modes.sort((a,b)=>rank(a.id)-rank(b.id))) {
    modes.set(mode.id, mode)
    scope.append(el('option', {value: mode.id}, mode.label))
    if (isHanime(mode.id) && currentHA !== mode.id) continue
    const src = mode.iconUrl || (mode.isPlugin ? '/icon.svg' : `/icons/${encodeURIComponent(mode.id)}.png`)
    const entry = {id: mode.id, label: mode.label, href: feedLink(mode.id), src}
    if (isHanime(mode.id)) {
      entry.title = '影视剧集 · 仅限成人'
      hanimeEntry = entry
    }
    entries.push(entry)
  }
  if (currentHA) {
    const narrow = matchMedia('(max-width: 28rem)')
    const sizeLabels = () => {
      for (const option of scope.options) {
        if (!isHanime(option.value)) continue
        option.textContent = hanimeOption(option.value, narrow.matches)
        option.setAttribute('aria-label', hanimeOption(option.value, false))
      }
    }
    sizeLabels()
    narrow.addEventListener('change', sizeLabels)
  }
  const logout = session.protected && button('退出登录', async () => {
    try {
      page.controller.abort()
      const r = await fetch('/logout', {method: 'POST'})
      if (!r.ok) throw new Error()
      location.replace('/')
    } catch { toast('退出失败，请重试') }
  }, 'logout')
  showPlatforms = platformNavigation(platforms, entries, logout)
  history.scrollRestoration = 'manual'
  window.addEventListener('popstate', render)
  window.addEventListener('pagehide', () => { page.controller.abort(); previous?.controller.abort() })
  window.addEventListener('pageshow', event => { if (event.persisted) location.reload() })
  render()
}
start().catch(error => document.querySelector('main').replaceChildren(
  status(error.message), button('重新连接', () => location.reload())))
