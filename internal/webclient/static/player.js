import { api, back, button, el, image, toast } from './ui.js'
import { openComic } from './comic.js'
import { danmakuButton, fullscreenButton, keepFullscreen, leaveFullscreen, mountMedia, spaceKey, unload, warm } from './media.js'
import { openBook } from './reader.js'
import { tiktokCommentButton } from './tiktok-verify.js'
import { isHanime } from './hanime.js'
import { pandaSaveButton } from './panda-save.js'
import { keepPrefs, loadPrefs, nextEpisode, onEnded, onNearEnd, savePrefs, speeds } from './playback.js'

// The address of an episode asked for ahead is used for so long: sites sign
// theirs for a few minutes or more.
const aheadMs = 5 * 60 * 1000
// A turn into the next episode says that it loads only once it takes this
// long: until then the last frame stays clean (#1483).
const quietMs = 1500

const release = session => api('/play/' + encodeURIComponent(session.sessionId), { method: 'DELETE', keepalive: true }).catch(() => {})

export function pandaGateLabel(extra) {
  const type = extra?.pandaRoomType
  const labels = [type === 'charge' ? '付费房' : type === 'fan' ? '粉丝房' : '', extra?.passwordRequired ? '密码房' : '']
  if (extra?.pandaReplay) labels.unshift('录播')
  else if (extra?.pandaReplayHint) labels.unshift('疑似录播')
  return labels.filter(Boolean).join(' · ')
}

function pandaFanTerms(rule) {
  if (!rule || ![rule.level, rule.hearts, rule.days].every(n => Number.isSafeInteger(n) && n > 0)) return '平台未提供粉丝等级有效期'
  return `粉丝 ${rule.level} 级 · 门槛 ${rule.hearts.toLocaleString('zh-CN')} 爱心 · 有效期 ${rule.days} 天`
}

export function pandaProfileButton(item, watch) {
  const name = item.author || item.extra?.roomId || '主播资料'
  const avatar = item.extra?.avatar
  return el('button', {type:'button', class:'panda-creator', title:'查看主播资料',
    'aria-label':'查看主播资料 · ' + name, onclick:() => showPandaProfile(item, watch)},
    avatar && el('img', {class:'anchor-avatar',src:image(avatar,'live'),alt:'',loading:'lazy',onerror:e=>e.target.remove()}),
    el('span', {}, name))
}

async function showPandaProfile(item, watch) {
  const id = item.id
  const controller = new AbortController()
  const {signal} = controller
  const body = el('div', {class:'profile-body'}, '正在读取主播资料…')
  const dialog = el('dialog', {class:'panda-profile','aria-label':'主播资料'},
    el('header', {class:'row'}, el('strong', {}, 'PandaLive'), button('关闭', () => dialog.close())), body)
  dialog.addEventListener('close', () => { controller.abort(); dialog.remove() }, {once:true})
  window.addEventListener('hashchange', () => dialog.close(), {signal})
  document.body.append(dialog)
  dialog.showModal()
  try {
    const qs = new URLSearchParams({id,extra:JSON.stringify({pandaProfile:true})})
    const {card} = await api('/modes/live/detail?' + qs, {signal})
    if (signal.aborted) return
    const q = card?.extra?.pandaProfile
    if (!q || 'pandalive:' + q.id !== id) throw new Error('profile unavailable')
    card.extra.pandaBookmarked = item.extra?.pandaBookmarked
    const stats = el('div', {class:'row'})
    for (const [n,label] of [[q.fans,'粉丝人数'],[q.bookmarks,'收藏人数']]) {
      if (Number.isSafeInteger(n) && n >= 0) stats.append(el('span', {},el('strong', {},n.toLocaleString('zh-CN')), ' ' + label))
    }
    const tag = pandaGateLabel({pandaRoomType:q.kind,passwordRequired:q.password,pandaReplay:q.replay,pandaReplayHint:q.hint})
    body.replaceChildren(el('div',{class:'row profile-id'},
      q.avatar && el('img',{src:image(q.avatar,'live'),alt:'',onerror:e=>e.target.remove()}),
      el('div',{},el('h2',{},q.nick || q.id),el('span',{class:'muted'},'@' + q.id)),pandaSaveButton(card,signal)))
    if (stats.childElementCount) body.append(stats)
    if (q.headline && q.headline !== q.nick) body.append(el('strong',{},q.headline))
    if (q.about && q.about !== q.headline) body.append(el('p',{class:'muted'},q.about))
    body.append(el('div',{class:'row profile-status'},
      el('strong',{class:q.live && (q.replay || q.hint) ? 'replay-label' : ''},q.live ? tag || '直播中' : '未开播'),
      q.live && q.viewers > 0 && el('span',{class:'muted'},q.viewers.toLocaleString('zh-CN') + ' 人观看')))
    if (q.live && q.kind === 'fan') body.append(el('span',{class:'muted'},pandaFanTerms(q.fanRule)))
    if (q.live && q.title) body.append(el('span',{},q.title))
    if (q.live && watch) body.append(button(q.replay ? '查看录播' : '进入直播间', () => { dialog.close(); watch() }, 'primary'))
  } catch {
    if (!signal.aborted) body.replaceChildren(el('p',{},'主播资料暂不可用'),button('重新加载', () => {dialog.close();showPandaProfile(item,watch)}))
  }
}

export async function openItem(root, item, signal, modeInfo = null) {
  const { source } = item
  const modeIsComic = Boolean(modeInfo?.capabilities?.includes('comic'))
  const title = el('h1', {}, item.title || '正在打开…')
  let playingTitle = title
  const heading = el('div', { class: 'row play-heading' }, button('返回', back), title)
  root.replaceChildren(heading, el('p', { class: 'muted' }, '正在加载详情…'))
  const panda = source === 'live' && item.id?.startsWith('pandalive:')
  let detail, card
  async function fetchDetail(item, signal, ahead) {
    const { id, extra } = item
    const query = new URLSearchParams({ id, siteKey: extra?.siteKey || '', extra: JSON.stringify(extra || {}) })
    let found
    try {
      found = await api(`/modes/${encodeURIComponent(source)}/detail?${query}`, { signal })
    } catch (err) {
      if (signal.aborted) return
      if (ahead || source === 'fanqie' || modeIsComic) throw err
      // Some live rooms and short videos can play even when metadata is unavailable.
      found = { card: item, routes: [] }
      toast(err.message)
    }
    const card = { ...item, ...found.card, extra: { ...extra, ...found.card.extra } }
    // A room may have reopened under different access rules since the listing.
    if (panda && found.card.extra?.platform === 'pandalive') {
      for (const key of ['pandaRoomType', 'passwordRequired', 'locked', 'pandaReplay', 'pandaReplayHint']) card.extra[key] = found.card.extra[key]
    }
    return { detail: found, card }
  }
  async function load(item, signal) {
    const found = await fetchDetail(item, signal)
    if (!signal.aborted) ({ detail, card } = found)
  }
  await load(item, signal)
  if (signal.aborted) return
  const isComic = modeIsComic || card.extra?.contentKind === 'comic'
  title.textContent = card.title || item.title || '详情'
  root.replaceChildren(heading)
  // A creator can be followed without starting playback (offline or password rooms).
  if (panda && !card.extra.locked) {
    const profile = pandaProfileButton(card)
    playingTitle = button(title.textContent, () => profile.click(), 'panda-title')
    title.replaceChildren(playingTitle)
    if (card.extra.pandaReplay || card.extra.pandaReplayHint) heading.prepend(el('span',{class:'replay-label'},card.extra.pandaReplay?'录播':'疑似录播'))
    heading.append(profile, pandaSaveButton(card, signal))
  }
  if (detail.postBody) {
    const post = detail.postBody
    root.append(el('article', { class: 'reader panel' }, post.blocks.map(block => {
      if (block.kind === 'image') return el('img', { src: image(post.images[block.imageIndex || 0], source), alt: '', loading: 'lazy' })
      const tag = { heading: 'h2', quote: 'blockquote' }[block.kind] || 'p'
      return el(tag, {}, block.runs?.map(run => run.text))
    })))
    return
  }
  const about = () => [el('summary', {}, '简介'),
    el('p', { class: 'muted' }, [card.author, detail.year, detail.area, ...(detail.tags || [])].filter(Boolean).join(' · ')),
    el('p', {}, detail.description || card.subtitle || '暂无简介')]
  const summary = el('details', { class: 'play-info' }, about())
  if (panda && card.extra.state === 'offline') {
    root.append(el('section', {class:'panel'}, el('p', {}, (card.author || '主播') + ' · 未开播'),
      el('div', {class:'row'}, ...interactionButtons(card, detail, signal),
        button('重新检测', () => openItem(root, item, signal)))), summary)
    return
  }
  if (isComic) {
    root.append(summary)
    return openComic(root, source, detail, signal)
  }
  if (source === 'fanqie') {
    root.append(el('div', { class: 'row' }, interactionButtons(card, detail, signal), summary))
    return openBook(root, detail, signal)
  }

  // One <video> plays every episode, and those of the next season, and stays
  // in the page: a browser leaves full screen when the element goes (#1483).
  const video = el('video', { controls: true, playsinline: true })
  video.hidden = true
  const overlay = el('div', { class: 'play-overlay' })
  const stage = el('div', { class: 'play-stage' }, video, overlay)
  const full = fullscreenButton(stage, video)
  if (full) stage.append(full)
  const options = el('div', { class: 'row play-options' })
  const choices = el('aside', { class: 'play-choices panel' })
  const actions = el('div', { class: 'row play-actions' })
  const comments = el('section', { class: 'comments' })
  const itemSignal = signal
  const ha = isHanime(source)
  const chat = panda ? el('aside', {class:'play-choices panel panda-chat',hidden:true}) : null
  if (panda && card.extra.isAdult) heading.append(el('span', {class:'age-pill'},'19+'))
  root.append(el('div', { class: 'play-layout' }, el('div', { class: 'play-main' }, stage, options, actions), choices), summary, comments)
  if (chat) choices.after(chat)
  let request, current, ahead, waitTimer, pandaPassword = ''
  signal.addEventListener('abort', () => {
    pandaPassword = ''
    current?.abort()
    clearTimeout(waitTimer)
    ahead?.drop()
    unload(video)
  }, { once: true })

  function promptPassword(message, resumeAt) {
    const input = el('input', {type:'password', required:true, maxlength:128, autocomplete:'off',
      placeholder:'房间密码', 'aria-label':'房间密码'})
    const form = el('form', {class:'panda-password', autocomplete:'off'},
      el('strong', {}, 'PandaLive 密码房'), el('span', {role:'alert'}, message), input,
      el('div', {class:'row'}, button('取消', back), el('button', {type:'submit', class:'primary'}, '进入直播间')))
    form.onsubmit = event => {
      event.preventDefault()
      if (itemSignal.aborted || !input.value || !form.isConnected) return
      pandaPassword = input.value
      input.value = ''
      play({}, resumeAt)
    }
    video.hidden = true
    overlay.replaceChildren(form)
    input.focus()
  }

  function promptAdmission(quote, resumeAt) {
    const {room, kind, account, hearts, balance, token} = quote || {}
    if (!['fan', 'charge'].includes(kind) || typeof room !== 'string' ||
        ('pandalive:' + room).toLowerCase() !== item.id.toLowerCase() || !account ||
        !Number.isSafeInteger(hearts) || hearts <= 0) return false
    const known = Number.isSafeInteger(balance) && balance >= 0
    const canPay = known && balance >= hearts && typeof token === 'string' && token.length > 0 && token.length <= 96
    const value = n => n.toLocaleString('zh-CN')
    const line = (title, text, style = '') => el('div', {class:'admission-line ' + style},
      el('span', {}, title), el('strong', {}, text))
    const panel = el('section', {class:'panda-admission', 'aria-label':'确认入场'},
      el('h2', {}, pandaGateLabel({pandaRoomType:kind}) + ' · #' + room),
      el('p', {}, '服务器账号 · ' + account),
      quote.replayHint && el('p', {class:'replay-warning',role:'alert'},
        el('b', {}, quote.replayHint === 'rec' ? '录播' : '疑似录播 [' + quote.replayHint + ']'),
        quote.replayHint === 'rec' ? '平台已标记为录播，赞助后观看录制内容' : '标题含录播标记，主播可能不在场'),
      kind === 'fan' && el('p', {}, pandaFanTerms(quote.fanRule)),
      quote.updated && el('p', {role:'alert'}, '价格或余额已变动，请重新确认'),
      line('入场所需爱心', '♥ ' + value(hearts), 'cost'),
      line('远程爱心余额', known ? value(balance) : '暂不可用'))
    if (canPay) panel.append(line('赞助后余额', value(balance - hearts)))
    else if (known && balance < hearts) panel.append(line('还差爱心', value(hearts - balance), 'shortfall'))
    else panel.append(el('p', {role:'alert'}, '当前无法确认入场，请重新检查'))
    const proceed = button(canPay ? '确认赞助 ' + value(hearts) + ' 爱心并进入' : '重新检查', () => {
      if (itemSignal.aborted || !panel.isConnected || proceed.disabled) return
      proceed.disabled = true
      play({}, resumeAt, undefined, canPay ? token : '')
    }, 'primary')
    panel.append(el('div', {class:'row'}, button('取消', back), proceed))
    video.hidden = true
    overlay.replaceChildren(panel)
    return true
  }

  // waiting says text over the picture: at once, or, in a turn made by itself
  // at the time since, once that takes long.
  function waiting(text, since) {
    clearTimeout(waitTimer)
    const say = () => overlay.replaceChildren(el('p', {}, text))
    if (!since) return say()
    overlay.replaceChildren()
    waitTimer = setTimeout(say, since + quietMs - Date.now())
  }

  // firstRequest is what plays item from where it was left.
  function firstRequest(item, detail, card) {
    const route = detail.routes?.find(r => r.id === detail.resumeRouteId) || detail.routes?.[0]
    const index = detail.resumeRouteId ? detail.resumeEpisodeIndex : Math.max(0, (item.episode || 1) - 1)
    const episode = route?.episodes?.find(ep => ep.index === index)
    return { route, index, request: { source, id: card.id, extra: card.extra, routeId: route?.id, episodeIndex: index, episodeId: episode?.id } }
  }

  // start plays item, whose detail is loaded, from where it was left.
  function start(item, since) {
    const first = firstRequest(item, detail, card)
    request = first.request
    showChoices(detail.routes || [], first.route?.episodes || [], first.index, patch => play(patch))
    if (source === 'hongguo') return play({}, undefined, since)
    return play({}, detail.resumePositionSec || item.progressSec || undefined, since)
  }

  // follow plays on into another item, such as the next season, on this page.
  async function follow(item, since) {
    history.pushState({ item, fromApp: true }, '', '#item?' + new URLSearchParams({ mode: source, id: item.id }))
    current?.abort()
    current = new AbortController()
    const { signal } = current
    waiting('正在加载详情…', since)
    const early = ahead?.item === item && (ahead.detail || await ahead.found.catch(() => null))
    if (signal.aborted) return
    if (early) ({ detail, card } = early)
    else await load(item, signal)
    if (signal.aborted) return
    title.textContent = card.title
    summary.replaceChildren(...about())
    comments.replaceChildren()
    return start(item, since)
  }

  // prepare asks for what plays next, a patch of the request or another item,
  // before the episode ends, and reads the start of its stream.
  function prepare({ patch, item }) {
    ahead?.drop()
    const control = new AbortController()
    const { signal } = control
    const mine = ahead = { item, found: item && fetchDetail(item, signal, true), warming: new AbortController() }
    mine.session = (async () => {
      const found = mine.detail = await mine.found
      signal.throwIfAborted()
      const next = found ? firstRequest(item, found.detail, found.card).request : { ...request, ...patch }
      mine.body = JSON.stringify(next)
      const session = await api('/play', { method: 'POST', body: next, signal })
      mine.at = Date.now()
      mine.ready = session
      if (!mine.warming.signal.aborted) warm(video, session, mine.warming.signal).catch(() => {}) // it then loads in its turn
      return session
    })()
    mine.session.catch(() => {}) // asked for again when it is needed
    mine.drop = () => {
      control.abort()
      mine.warming.abort()
      mine.session.then(release, () => {})
    }
  }

  // takeAhead is what prepare asked for with this request, if it is still good:
  // ready once the session has come. What it asked for otherwise is let go.
  function takeAhead(request) {
    const mine = ahead
    ahead = null
    if (!mine) return
    if (mine.body !== JSON.stringify(request) || Date.now() - mine.at > aheadMs) return void mine.drop()
    return mine
  }

  async function play(patch, resumeAt, since, confirmToken = '') {
    current?.abort()
    current = new AbortController()
    const { signal } = current
    if (since) keepFullscreen(video, signal)
    request = { ...request, ...patch }
    options.replaceChildren()
    actions.replaceChildren()
    if (!ha) comments.replaceChildren()
    if (chat) {
      chat.hidden = true
      chat.replaceChildren()
    }
    const mine = takeAhead(request)
    // A session that is ready goes into the <video> before its ended event is
    // over: the system's player in full screen never finds it without a stream.
    if (mine?.ready) show(mine.ready, true, resumeAt, since, signal)
    mine?.warming.abort() // the player reads the stream itself from here
    if (mine?.ready) return
    video.pause()
    waiting(confirmToken ? '正在确认入场，请勿重复操作…' : '正在获取播放地址…', since)
    const early = await mine?.session.catch(() => {})
    let session = early
    try {
      // Passwords stay out of route parameters, card.extra and history.
      const body = { ...request }
      if (panda && pandaPassword) body.pandaPassword = pandaPassword
      // A confirmation belongs to this one POST, never to the reusable player request.
      if (panda && confirmToken) body.pandaConfirm = confirmToken
      if (!early && !signal.aborted) session = await api('/play', { method: 'POST', body, signal })
    } catch (err) {
      if (signal.aborted) return
      clearTimeout(waitTimer)
      leaveFullscreen(video)
      if (panda && err.code === 'panda_admission' && promptAdmission(err.admission, resumeAt)) return
      if (panda && ['panda_password_required', 'panda_password_rejected'].includes(err.code)) {
        pandaPassword = ''
        return promptPassword(err.message, resumeAt)
      }
      const message = panda && confirmToken ? '请先核对入场权限和余额。重新检查不会再次扣费。' : err.message
      overlay.replaceChildren(el('p', { role: 'alert' }, message), button(panda ? '重新检查' : '重试', () => play({}, resumeAt)))
      if (ha && !comments.childElementCount) showComments(comments, { source, id: card.id || item.id }, itemSignal)
      return
    }
    if (signal.aborted) return session && release(session)
    show(session, Boolean(early), resumeAt, since, signal)
  }

  // show plays session, which was asked for ahead or just now.
  function show(session, early, resumeAt, since, signal) {
    clearTimeout(waitTimer)
    const active = session.routes?.find(r => r.active)
    const episodes = session.episodes || []
    const episodeIndex = episodes.length ? session.currentEpisodeIndex : request.episodeIndex
    const ep = episodes.find(e => e.index === episodeIndex)
    request = { ...request, routeId: active?.id || request.routeId, episodeIndex, episodeId: ep?.id || request.episodeId }
    playingTitle.textContent = session.title || card.title
    if (panda && session.pandaReplay) {
      const badge = heading.querySelector('.replay-label')
      if (badge) badge.textContent = '录播'
      else heading.prepend(el('span',{class:'replay-label'},'录播'))
    }
    video.hidden = false
    video.setAttribute('aria-label', session.title || '播放器')
    stage.classList.toggle('vertical', session.isVertical || card.isVertical)
    if (!session.isLive) trackProgress(video, session, card, episodeIndex, ep, signal)
    signal.addEventListener('abort', () => release(session), { once: true })
    keepPrefs(video, signal)
    spaceKey(stage, video, signal)
    const media = mountMedia(overlay, video, session, resumeAt ?? session.resumePositionSec, signal,
      early && (() => play({}, resumeAt, since))) // its address may have gone bad meanwhile
    const sameTime = patch => play(patch, video.currentTime)
    for (const [key, name, values] of [
      ['quality', '画质', session.qualities], ['audioQuality', '音质', session.audioQualities], ['audioTrack', '音轨', session.audioTracks],
    ]) {
      if (!values?.length) continue
      options.append(selector(name, values, values.find(v => v.active)?.id || request[key], id => sameTime({ [key]: id })))
    }
    if (!session.isLive) {
      const { rate, autoNext } = loadPrefs()
      const speed = selector('倍速', [...new Set([...speeds, rate])].sort((a, b) => a - b).map(id => ({ id, label: id + '×' })), rate, value => {
        savePrefs({ rate: Number(value) })
        video.playbackRate = Number(value)
      })
      video.addEventListener('ratechange', () => { speed.querySelector('select').value = String(video.playbackRate) }, { signal })
      const auto = el('input', { type: 'checkbox', checked: autoNext, onchange: () => savePrefs({ autoNext: auto.checked }) })
      options.append(speed, el('label', { title: '播完自动播放下一集' }, auto, '自动连播'))
      const list = episodes.length ? episodes : detail.routes?.find(r => r.id === request.routeId)?.episodes || []
      // next is what plays after the episode: another of this item, or another item.
      const next = () => {
        if (!loadPrefs().autoNext) return
        const ep = nextEpisode(list, episodeIndex)
        if (ep) return { patch: { episodeIndex: ep.index, episodeId: ep.id } }
        const after = session.nextCard
        if (!after?.id) return
        if (after.id === request.id) return { patch: { episodeIndex: Math.max(0, (after.episode || 1) - 1), episodeId: '' } }
        return { item: after }
      }
      onNearEnd(video, session.durationSec, () => {
        const then = next()
        if (!then) return false
        prepare(then)
      }, signal)
      onEnded(video, session.durationSec, () => {
        const then = next()
        if (then?.item) return follow(then.item, Date.now())
        if (then) return play(then.patch, undefined, Date.now())
      }, signal)
    }
    const toggle = danmakuButton(media, session.danmaku, signal, chat)
    if (toggle) options.append(toggle)
    options.append(button('重新加载', () => sameTime({})))
    if (session.description) summary.lastChild.textContent = session.description
    const target = { ...session, source, id:session.id || card.id, authorId: session.authorId || card.authorId }
    if (panda && session.authorAvatar) actions.append(el('img',{src:image(session.authorAvatar,source),class:'anchor-avatar',alt:'',onerror:e=>e.target.remove()}))
    // For a collection, actions and comments belong to the video being shown.
    if (source === 'hongguo' && ep?.id) target.id = `${card.id}:${ep.id}`
    else if ((source === 'douyin' && ep?.id) || (source === 'bili' && /^(BV|ep)/.test(ep?.id))) target.id = ep.id
    const author = source === 'tiktok' && target.authorId ? el('a', {
      href: '#feed?' + new URLSearchParams({mode:source, channel:'author:'+target.authorId})
    }, session.author || card.author || '作者主页') :
      el('span', { class: 'muted' }, [session.author, session.subtitle].filter(Boolean).join(' · '))
    actions.append(author,
      ...interactionButtons(target, session.actions || {}, signal))
    if (source === 'tiktok') {
      const handle = card.extra?.handle
      const url = handle && /^\d+$/.test(target.id) ?
        'https://www.tiktok.com/@'+encodeURIComponent(handle)+'/video/'+target.id : 'https://www.tiktok.com/'
      actions.append(el('a', {href:url, target:'_blank', rel:'noopener noreferrer'}, '在官网打开'))
      if (!session.actions?.canFollow) actions.append(el('a', {href:'#accounts?mode=tiktok'}, '检查 TikTok 授权'))
    }
    showChoices(session.routes || [], episodes, episodeIndex, sameTime)
    // Changing quality keeps the same HAnime1 work and its open threads.
    if (!session.isLive && (!ha || !comments.childElementCount)) {
      showComments(comments, target, ha ? itemSignal : signal)
    }
  }

  function showChoices(routes, episodes, selected, switchRoute) {
    choices.replaceChildren()
    choices.hidden = routes.length <= 1 && episodes.length <= 1
    if (routes.length > 1) {
      choices.append(selector('线路', routes, request.routeId, routeId => {
        const list = routes.find(r => r.id === routeId)?.episodes || detail.routes?.find(r => r.id === routeId)?.episodes
        const ep = list?.find(e => e.index === selected) || list?.[0]
        switchRoute({ routeId, episodeIndex: ep?.index ?? selected, episodeId: ep?.id || '' })
      }))
    }
    if (episodes.length <= 1) return
    const list = el('div', { class: 'episode-list' })
    for (const ep of episodes) {
      const item = button((ep.watched ? '已看 · ' : '') + (ep.title || `第 ${ep.index + 1} 集`),
        () => play({ episodeIndex: ep.index, episodeId: ep.id }))
      if (ep.index === selected) {
        item.className = 'active'
        item.setAttribute('aria-current', 'true')
      }
      list.append(item)
    }
    choices.append(el('h2', {}, `选集 · ${episodes.length}`), list)
    const active = list.querySelector('.active')
    if (active) list.scrollTop = active.offsetTop - list.clientHeight / 2
  }
  return start(item)
}

function selector(label, values, active, onChange) {
  const select = el('select', { onchange: () => onChange(select.value) },
    values.map(v => el('option', { value: v.id, selected: v.id === active }, v.label || v.name || v.id)))
  return el('label', {}, label, select)
}

function trackProgress(video, session, card, episodeIndex, episode, signal) {
  const { source, id, sessionId } = session
  // Douyin IDs exceed JavaScript's integer precision. Older browsers can resume by episodeIndex.
  let ref = episode?.ref
  if (ref && !Number.isSafeInteger(ref)) {
    ref = /^\d+$/.test(episode.id) && Number(episode.id) === ref ? JSON.rawJSON?.(episode.id) : undefined
  }
  let last = -1
  function report(flush) {
    const positionSec = Math.floor(video.currentTime)
    if (!positionSec || last === positionSec && !flush) return
    last = positionSec
    const durationSec = Number.isFinite(video.duration) ? Math.floor(video.duration) : session.durationSec
    const body = {
      source, id, sessionId, positionSec, durationSec, episodeIndex, ref, finished: video.ended, flush,
      card: {
        source, id, title: session.title || card.title, author: session.author || card.author,
        authorId: session.authorId || card.authorId, cover: session.cover || card.cover,
        subtitle: session.subtitle || card.subtitle, episode: episodeIndex + 1, totalEpisodes: session.episodes?.length,
        durationSec, progressSec: positionSec, isVertical: session.isVertical,
      },
    }
    api('/play/progress', { method: 'POST', body, keepalive: flush }).catch(() => {
      if (!signal.aborted) toast('观看进度保存失败')
    })
  }
  const timer = setInterval(() => report(false), 10000)
  video.addEventListener('pause', () => report(true), { signal })
  if (source === 'hongguo') video.addEventListener('seeked', () => report(true), { signal })
  document.addEventListener('visibilitychange', () => { if (document.hidden) report(true) }, { signal })
  signal.addEventListener('abort', () => {
    clearInterval(timer)
    report(true)
  }, { once: true })
}

export function interactionButtons({ source, id, authorId }, actions, signal) {
  const collect = { fanqie: '加入书架', comic: '加入书架', hongguo: '追剧', renren: '追剧' }[source] || '收藏'
  const panda = source === 'live' && id?.startsWith('pandalive:')
  const result = []
  for (const [action, name, can, state] of [
    ['like', '点赞', 'canLike', 'liked'], ['collect', collect, 'canCollect', 'collected'], ['follow', '关注', 'canFollow', 'followed'],
  ]) {
    if (!actions[can] || (panda && action === 'follow')) continue
    const control = button(name, async () => {
      control.disabled = true
      try {
        const body = { source, id, authorId, action, on: !actions[state] }
        const updated = await api('/play/interact', { method: 'POST', body, signal })
        actions[state] = updated[state]
        refresh()
      } catch (err) {
        if (!signal.aborted) toast(err.message)
      } finally {
        control.disabled = false
      }
    })
    function refresh() {
      control.setAttribute('aria-pressed', String(actions[state]))
      control.classList.toggle('active', actions[state])
      control.textContent = actions[state] ? (name === '加入书架' ? '移出书架' : '取消' + name) : name
    }
    refresh()
    result.push(control)
  }
  return result
}

function showComments(root, { source, id, actions }, signal) {
  const endpoint = `/modes/${encodeURIComponent(source)}/comments`
  const tt = source === 'tiktok'
  const ha = isHanime(source)
  const threaded = tt || ha
  const messages = el('ol')
  const more = button('查看评论' + (actions?.commentCount ? ` (${actions.commentCount})` : ''), () => load())
  const input = el('textarea', { required: true, rows: 2, 'aria-label': '评论内容', placeholder: '写下你的想法' })
  const submit = el('button', { class: 'primary' }, '发表评论')
  const form = el('form', { hidden: true, onsubmit: post }, input, submit)
  const controls = threaded && el('div', {class:'row comment-tools'}, more)
  root.replaceChildren(messages, controls || more)
  if (!ha) root.prepend(form)
  let cursor = ''
  let replyId = ''
  const heading = el('h2', {}, more.textContent.replace('查看', ''))
  const feedback = el('p', {class:'muted',role:'status'})
  const account = el('a', {href:'#accounts?mode=tiktok',hidden:true}, '授权 TikTok 后可互动')
  const cancel = button('取消回复', () => replyTo(null))
  if (tt) {
    root.prepend(heading,feedback,account)
    form.prepend(cancel)
    cancel.hidden = true
  }
  if (ha) root.prepend(heading, feedback)
  if (threaded) load()
  function replyTo(msg) {
    replyId = msg?.id || ''
    cancel.hidden = !replyId
    input.placeholder = replyId ? '回复 '+msg.author : '写下你的想法'
    submit.textContent = replyId ? '发送回复' : '发表评论'
    input.focus()
  }
  function message(msg, parent = false) {
    const li = el('li', {}, el('strong', {}, msg.author), el('small', { class: 'muted' }, msg.timeText),
      el('p', {}, msg.replyTo && '回复 '+msg.replyTo+' · ', msg.text),
      msg.replies?.map(r => el('blockquote', {}, r.author, ' · ', r.text)))
    if (ha) {
      if (msg.avatar?.startsWith('/api/v1/image?')) {
        li.prepend(el('img', {class:'comment-avatar', loading:'lazy', alt:'', src:msg.avatar, onerror:e=>e.target.remove()}))
      }
      if (msg.pinned) li.prepend(el('small', {class:'muted'}, '置顶 '))
    }
    if (threaded) {
      for (const src of msg.images || []) {
        if (typeof src !== 'string' || !src.startsWith('/api/v1/image?')) continue
        li.append(el('img', {class:'comment-photo',loading:'lazy',src,alt:'评论图片'}))
      }
    }
    if (!threaded || !msg.id) return li
    const tools = el('div',{class:'row comment-tools'})
    li.append(tools)
    if (tt && !form.hidden) {
      const like = button('', async () => {
        if (like.disabled) return
        like.disabled = true
        try {
          const result = await api(endpoint+'/like', {method:'POST', signal, body:{id,commentId:msg.id,like:!msg.liked}})
          if (result.liked !== !!msg.liked) msg.likeCount = Math.max(0,(msg.likeCount || 0) + (result.liked ? 1 : -1))
          msg.liked = result.liked
          refresh()
        } catch (err) {
          if (!signal.aborted) toast(err.message)
        } finally { like.disabled = false }
      })
      function refresh() {
        like.textContent = (msg.liked ? '取消点赞' : '点赞') + (msg.likeCount ? ' · '+msg.likeCount : '')
        like.setAttribute('aria-pressed', String(!!msg.liked))
      }
      refresh()
      tools.append(like)
      if (parent) tools.append(button('回复', () => { if (!submit.disabled) replyTo(msg) }))
    } else if (msg.likeCount) tools.append(el('span',{class:'muted'},msg.likeCount+' 赞'))
    if (parent && msg.replyCount > 0) {
      const replies = el('ol',{class:'comment-replies'})
      let next = ''
      const expand = button('查看回复 · '+msg.replyCount, async () => {
        expand.disabled = true
        try {
          const result = await api(endpoint+'?'+new URLSearchParams({id,replyId:msg.id,cursor:next}),{signal})
          if (signal.aborted) return
          for (const child of result.items || []) replies.append(message(child))
          if (!replies.childElementCount) replies.append(el('li',{class:'muted'},'暂无可见回复'))
          next = result.nextCursor
          expand.hidden = !next
          expand.textContent = '更多回复'
        } catch (err) {
          if (!signal.aborted) toast(err.message)
        } finally { expand.disabled=false }
      })
      tools.append(expand)
      li.append(replies)
    }
    return li
  }
  async function load() {
    more.disabled = true
    if (threaded) {
      controls.replaceChildren(more)
      feedback.textContent = '正在加载评论…'
    }
    try {
      const page = await api(endpoint + '?' + new URLSearchParams({ id, cursor }), { signal })
      if (signal.aborted) return
      if (!cursor) {
        messages.replaceChildren()
        form.hidden = ha || !page.canPost
        if (tt) account.hidden = !!page.canPost
        if (!page.items?.length) messages.append(el('li', { class: 'muted' }, '暂无评论'))
      }
      feedback.textContent = ''
      for (const msg of page.items || []) messages.append(message(msg, true))
      cursor = page.nextCursor
      more.hidden = !cursor
      more.textContent = '加载更多评论'
    } catch (err) {
      if (signal.aborted) return
      if (threaded) {
        feedback.textContent = err.message
        if (tt) {
          const check = tiktokCommentButton(signal, load, id, err)
          if (check) controls.prepend(check)
          account.hidden = err.code !== 'need_login'
          account.textContent = '授权 TikTok 后可互动'
        }
        more.hidden = false
        more.textContent = '重新加载评论'
      } else toast(err.message)
    } finally {
      more.disabled = false
    }
  }
  async function post(event) {
    event.preventDefault()
    if (submit.disabled || !input.value.trim()) return
    submit.disabled = true
    input.readOnly = cancel.disabled = true
    try {
      const body = { id, text: input.value.trim() }
      if (replyId) body.replyId = replyId
      await api(endpoint, { method: 'POST', body, signal })
      if (signal.aborted) return
      input.value = ''
      if (replyId) replyTo(null)
      toast('评论已发送')
      cursor = ''
      await load()
    } catch (err) {
      if (!signal.aborted) toast(err.message)
    } finally {
      input.readOnly = cancel.disabled = false
      submit.disabled = false
    }
  }
}
