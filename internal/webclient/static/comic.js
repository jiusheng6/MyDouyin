import { api, button, el, image, toast } from './ui.js'

const READ_MODE_KEY = 'comic-read-mode'
const VALID_MODES = ['strip', 'ltr', 'rtl']
const PROMPT_POLL_MS = 600
const NETWORK_MODES = [
  ['global', '跟随全局'],
  ['direct', '直连'],
  ['custom', '自定义代理'],
]

function normalizeNetworkMode(raw) {
  return raw === 'direct' || raw === 'custom' ? raw : 'global'
}

function safeHttpUrl(raw) {
  const s = String(raw || '').trim()
  if (!s) return ''
  try {
    const u = new URL(s)
    if (u.protocol === 'http:' || u.protocol === 'https:') return u.href
  } catch { /* ignore invalid URL */ }
  return ''
}

function safePromptImageUrl(raw) {
  if (typeof raw !== 'string') return ''
  const s = raw.trim()
  if (!s.startsWith('data:image/')) return ''
  if (!/^data:image\/[a-zA-Z0-9.+-]+(?:;[a-zA-Z0-9=.-]+)*,/.test(s)) return ''
  return s
}

function formatPromptNotice(notice) {
  const title = String(notice?.title || '').trim()
  const msg = String(notice?.message || '').trim()
  if (title && msg) return `${title}: ${msg}`
  return msg || title
}

function loadReadMode() {
  const saved = localStorage.getItem(READ_MODE_KEY)
  return VALID_MODES.includes(saved) ? saved : 'strip'
}

function unwrapEpisodeId(raw) {
  const s = String(raw || '').trim()
  if (s.length >= 3 && s.length % 2 === 1) {
    const mid = (s.length - 1) >> 1
    if (s[mid] === '|' && s.slice(0, mid) === s.slice(mid + 1)) return s.slice(0, mid)
  }
  return s
}

function normalizeRoutes(routes) {
  return (routes || []).map((r, i) => ({
    id: r.id || String(i),
    name: r.name || r.id || `分组 ${i + 1}`,
    episodes: (r.episodes || []).map((ep, j) => ({
      ...ep,
      id: unwrapEpisodeId(ep.id),
      title: ep.title || `第 ${(ep.index ?? j) + 1} 话`,
    })),
  })).filter(r => r.episodes.length > 0)
}

export function openComic(root, mode, detail, signal) {
  const bookId = detail.card?.id || ''
  const base = `/modes/${encodeURIComponent(mode)}/comic`
  const routes = normalizeRoutes(detail.routes)

  let readMode = loadReadMode()
  let activeRouteIndex = Math.max(0, routes.findIndex(r => r.id === detail.resumeRouteId))
  let chapter = null
  let currentPage = 0
  let chapterController = null
  let observer = null
  let saveTimer = null
  let lastSavedKey = ''
  let preloaded = new Set()
  let stripPages = []

  const groupSelect = routes.length > 1
    ? el('select', { 'aria-label': '章节分组', onchange: () => switchGroup(Number(groupSelect.value)) },
        routes.map((r, i) => el('option', { value: String(i), selected: i === activeRouteIndex }, r.name)))
    : null
  const chapterSelect = el('select', { 'aria-label': '章节目录', onchange: () => loadChapter(chapterSelect.value, 0) })
  const prevChapterBtn = button('上一话', () => chapter?.prevId && loadChapter(chapter.prevId, 0))
  const nextChapterBtn = button('下一话', () => chapter?.nextId && loadChapter(chapter.nextId, 0), 'primary')
  const pageInput = el('input', {
    type: 'number', min: '1', inputmode: 'numeric', 'aria-label': '页码，输入后回车跳转',
    onchange: () => goToPage(Math.trunc(Number(pageInput.value)) - 1),
  })
  const counter = el('span', {}, '/ -')
  const pager = el('label', { class: 'comic-counter comic-page-jump muted' }, pageInput, counter)

  const modeLabels = [
    ['strip', '条漫'],
    ['ltr', '左开翻页'],
    ['rtl', '右开翻页'],
  ]
  const modeButtons = modeLabels.map(([id, text]) => {
    const btn = button(text, () => setReadMode(id))
    btn.dataset.mode = id
    return btn
  })
  const modeGroup = el('div', { class: 'comic-mode-group', role: 'group', 'aria-label': '阅读模式' }, ...modeButtons)

  let collected = Boolean(detail.collected)
  let collectBtn = null
  if (detail.canCollect !== false) {
    collectBtn = button('', async () => {
      collectBtn.disabled = true
      try {
        const next = !collected
        const updated = await api('/play/interact', {
          method: 'POST',
          body: { source: mode, id: bookId, action: 'collect', on: next },
          signal,
        })
        collected = updated?.collected ?? next
        syncCollectButton()
        toast(collected ? '已加入书架' : '已移出书架')
      } catch (err) {
        if (!signal.aborted) toast(err.message)
      } finally {
        collectBtn.disabled = false
      }
    })
    syncCollectButton()
  }

  function syncCollectButton() {
    if (!collectBtn) return
    collectBtn.textContent = collected ? '移出书架' : '加入书架'
    collectBtn.setAttribute('aria-pressed', String(collected))
    collectBtn.classList.toggle('active', collected)
  }

  function syncModeButtons() {
    for (const btn of modeButtons) {
      const active = btn.dataset.mode === readMode
      btn.classList.toggle('active', active)
      btn.setAttribute('aria-pressed', String(active))
    }
  }
  syncModeButtons()

  function populateChapters(routeIdx, selectedId = '') {
    activeRouteIndex = routeIdx
    if (groupSelect) groupSelect.value = String(routeIdx)
    const eps = routes[routeIdx]?.episodes || []
    chapterSelect.replaceChildren(...eps.map(ep => el('option', { value: ep.id }, ep.title)))
    if (selectedId) {
      if (!eps.some(ep => ep.id === selectedId)) {
        chapterSelect.append(el('option', { value: selectedId }, chapter?.title || selectedId))
      }
      chapterSelect.value = selectedId
    }
    chapterSelect.disabled = chapterSelect.options.length === 0
  }

  function switchGroup(routeIdx) {
    if (routeIdx < 0 || routeIdx >= routes.length) return
    populateChapters(routeIdx)
    const first = routes[routeIdx]?.episodes?.[0]
    if (first) loadChapter(first.id, 0)
  }

  function syncChapterControls(data) {
    const cid = unwrapEpisodeId(data.chapterId)
    let foundRoute = routes.findIndex(r => r.episodes.some(ep => ep.id === cid))
    if (foundRoute < 0) foundRoute = activeRouteIndex
    if (routes.length > 0) {
      populateChapters(foundRoute, cid)
    } else {
      chapterSelect.replaceChildren(el('option', { value: cid }, data.title || cid))
      chapterSelect.value = cid
      chapterSelect.disabled = false
    }
    prevChapterBtn.disabled = !data.prevId
    nextChapterBtn.disabled = !data.nextId
  }

  const tools = el('div', { class: 'row comic-tools' },
    groupSelect,
    chapterSelect,
    prevChapterBtn,
    nextChapterBtn,
    modeGroup,
    pager,
    collectBtn,
  )
  const viewer = el('section', { class: 'comic-viewer', 'aria-label': '漫画阅读区' })
  root.append(tools, viewer)

  function updateCounter() {
    const total = chapter?.pages?.length || 0
    counter.textContent = `/ ${total}`
    pageInput.disabled = total === 0
    pageInput.max = String(total)
    if (document.activeElement !== pageInput) pageInput.value = total > 0 ? String(currentPage + 1) : ''
  }

  // An empty box goes nowhere; a page past either end goes to that end.
  function goToPage(idx) {
    const total = chapter?.pages?.length || 0
    if (total > 0 && pageInput.value !== '') {
      currentPage = Math.max(0, Math.min(total - 1, idx))
      if (readMode === 'strip') stripPages[currentPage].scrollIntoView({ behavior: 'auto', block: 'start' })
      else viewer.querySelector('.comic-paged')._showPage(currentPage)
      scheduleProgress()
    }
    updateCounter()
    if (total > 0) pageInput.value = String(currentPage + 1)
  }

  function reportProgress(flush = false) {
    clearTimeout(saveTimer)
    saveTimer = null
    if (!chapter || !bookId || !chapter.chapterId) return
    const totalPages = chapter.pages?.length || 0
    const pageIndex = totalPages > 0 ? Math.max(0, Math.min(totalPages - 1, currentPage)) : 0
    const key = `${chapter.chapterId}:${pageIndex}`
    if (!flush && key === lastSavedKey) return
    lastSavedKey = key
    const scrollFraction = totalPages > 1 ? pageIndex / (totalPages - 1) : 1
    api(`${base}/progress`, {
      method: 'POST',
      body: {
        bookId,
        chapterId: chapter.chapterId,
        chapterTitle: chapter.title || '',
        chapterIndex: chapter.index || 0,
        pageIndex,
        totalPages,
        scrollFraction,
      },
      keepalive: flush,
    }).catch(() => {
      if (lastSavedKey === key) lastSavedKey = ''
    })
  }

  function scheduleProgress() {
    clearTimeout(saveTimer)
    saveTimer = setTimeout(() => reportProgress(false), 800)
  }

  function disconnectObserver() {
    if (observer) {
      observer.disconnect()
      observer = null
    }
  }

  function setReadMode(nextMode) {
    if (!VALID_MODES.includes(nextMode) || nextMode === readMode) return
    readMode = nextMode
    localStorage.setItem(READ_MODE_KEY, readMode)
    syncModeButtons()
    if (chapter) renderChapter(currentPage)
  }

  function preloadAround(idx) {
    const pages = chapter?.pages || []
    for (const offset of [1, 2]) {
      const pg = pages[idx + offset]
      if (!pg?.url) continue
      const src = image(pg.url, mode)
      if (!src || preloaded.has(src)) continue
      preloaded.add(src)
      const img = new Image()
      img.src = src
    }
  }

  function makePageImage(pg, idx, lazy) {
    const src = image(pg.url, mode)
    const attrs = {
      src,
      alt: `第 ${idx + 1} 页`,
      decoding: 'async',
    }
    if (lazy) attrs.loading = 'lazy'
    if (pg.width > 0 && pg.height > 0) {
      attrs.width = pg.width
      attrs.height = pg.height
    }
    const img = el('img', attrs)
    img.addEventListener('error', () => {
      const parent = img.parentElement
      if (!parent || parent.querySelector('.comic-retry')) return
      const retry = button(`第 ${idx + 1} 页加载失败，点击重试`, () => {
        retry.remove()
        img.hidden = false
        img.src = ''
        img.src = src
      }, 'comic-retry')
      img.hidden = true
      parent.append(retry)
    })
    return img
  }

  function renderStrip(targetPage) {
    disconnectObserver()
    const pages = chapter.pages || []
    const strip = el('div', { class: 'comic-strip' })
    const pageEls = pages.map((pg, idx) => {
      const wrap = el('div', { class: 'comic-page', 'data-page': String(idx) }, makePageImage(pg, idx, true))
      strip.append(wrap)
      return wrap
    })
    stripPages = pageEls
    const bottom = el('div', { class: 'row comic-bottom' },
      button('上一话', () => chapter?.prevId && loadChapter(chapter.prevId, 0)),
      button('下一话', () => chapter?.nextId && loadChapter(chapter.nextId, 0), 'primary'),
    )
    bottom.children[0].disabled = !chapter.prevId
    bottom.children[1].disabled = !chapter.nextId
    viewer.replaceChildren(strip, bottom)

    if (typeof IntersectionObserver === 'function' && pageEls.length > 0) {
      const ratios = new Map()
      observer = new IntersectionObserver(entries => {
        for (const entry of entries) {
          const idx = Number(entry.target.dataset.page)
          if (entry.isIntersecting) ratios.set(idx, entry.intersectionRatio)
          else ratios.delete(idx)
        }
        if (ratios.size === 0) return
        let bestIdx = currentPage
        let bestRatio = -1
        for (const [idx, ratio] of ratios.entries()) {
          if (ratio > bestRatio || (ratio === bestRatio && idx < bestIdx)) {
            bestRatio = ratio
            bestIdx = idx
          }
        }
        if (bestIdx !== currentPage) {
          currentPage = bestIdx
          updateCounter()
          scheduleProgress()
        }
      }, { threshold: [0.1, 0.4, 0.7] })
      for (const node of pageEls) observer.observe(node)
    }

    if (targetPage > 0 && pageEls[targetPage]) {
      pageEls[targetPage].scrollIntoView({ behavior: 'auto', block: 'start' })
    }
  }

  function renderPaged() {
    disconnectObserver()
    const pages = chapter.pages || []
    const rtl = readMode === 'rtl'
    const stage = el('div', { class: 'comic-stage' })
    const leftBtn = button(rtl ? '← 下一页' : '← 上一页', () => stepPage(rtl ? 1 : -1))
    const rightBtn = button(rtl ? '上一页 →' : '下一页 →', () => stepPage(rtl ? -1 : 1))
    const pageInfo = el('span', { class: 'comic-counter muted' })
    const nav = el('div', { class: 'row comic-paged-nav' }, leftBtn, pageInfo, rightBtn)
    const box = el('div', { class: 'comic-paged' }, stage, nav)
    viewer.replaceChildren(box)

    function showPage(idx) {
      currentPage = Math.max(0, Math.min(pages.length - 1, idx))
      const pg = pages[currentPage]
      stage.replaceChildren(makePageImage(pg, currentPage, false))
      updateCounter()
      pageInfo.textContent = `${currentPage + 1} / ${pages.length}`
      leftBtn.disabled = rtl ? (!chapter.nextId && currentPage >= pages.length - 1) : (!chapter.prevId && currentPage <= 0)
      rightBtn.disabled = rtl ? (!chapter.prevId && currentPage <= 0) : (!chapter.nextId && currentPage >= pages.length - 1)
      preloadAround(currentPage)
      scheduleProgress()
    }

    stage.addEventListener('click', event => {
      if (event.target.closest('button')) return
      const rect = stage.getBoundingClientRect()
      const clickedLeft = (event.clientX - rect.left) < rect.width / 2
      if (clickedLeft) stepPage(rtl ? 1 : -1)
      else stepPage(rtl ? -1 : 1)
    })

    box._showPage = showPage
    showPage(currentPage)
  }

  function stepPage(delta) {
    if (!chapter || readMode === 'strip') return
    const pages = chapter.pages || []
    if (!pages.length) return
    const next = currentPage + delta
    if (next >= 0 && next < pages.length) {
      const box = viewer.querySelector('.comic-paged')
      box?._showPage?.(next)
      return
    }
    if (next >= pages.length) {
      if (chapter.nextId) loadChapter(chapter.nextId, 0)
      else toast('已是最后一页')
    } else if (next < 0) {
      if (chapter.prevId) loadChapter(chapter.prevId, 'last')
      else toast('已是第一页')
    }
  }

  function renderChapter(targetPage = 0) {
    const pages = chapter?.pages || []
    if (!pages.length) {
      disconnectObserver()
      currentPage = 0
      updateCounter()
      viewer.replaceChildren(el('p', { class: 'muted status' }, '本话暂无图片'))
      return
    }
    if (targetPage === 'last') currentPage = pages.length - 1
    else currentPage = Math.max(0, Math.min(pages.length - 1, Number(targetPage) || 0))
    updateCounter()
    if (readMode === 'strip') renderStrip(currentPage)
    else renderPaged()
    reportProgress(false)
  }

  async function loadChapter(epId, targetPage = null) {
    reportProgress(false)
    chapterController?.abort()
    chapterController = new AbortController()
    const chSignal = chapterController.signal
    disconnectObserver()
    preloaded = new Set()
    chapter = null
    lastSavedKey = ''
    prevChapterBtn.disabled = nextChapterBtn.disabled = chapterSelect.disabled = true
    if (groupSelect) groupSelect.disabled = true
    counter.textContent = '/ -'
    pageInput.value = ''
    pageInput.disabled = true
    viewer.replaceChildren(el('p', { class: 'muted status' }, '正在载入章节图片…'))
    try {
      const q = new URLSearchParams({ id: bookId })
      if (epId) q.set('ep', epId)
      const data = await api(`${base}/chapter?${q}`, { signal: chSignal })
      if (signal.aborted || chSignal.aborted) return
      chapter = data
      syncChapterControls(data)
      const initialPage = targetPage !== null ? targetPage : (data.pageIndex || 0)
      renderChapter(initialPage)
      if (epId) tools.scrollIntoView({ behavior: 'auto', block: 'start' })
    } catch (err) {
      if (signal.aborted || chSignal.aborted) return
      viewer.replaceChildren(
        el('div', { class: 'panel problem', role: 'alert' },
          el('p', {}, err.message),
          button('重试', () => loadChapter(epId, targetPage), 'primary')))
    } finally {
      if (!signal.aborted && !chSignal.aborted) {
        chapterSelect.disabled = chapterSelect.options.length === 0
        if (groupSelect) groupSelect.disabled = false
      }
    }
  }

  window.addEventListener('keydown', event => {
    if (readMode === 'strip' || !chapter) return
    if (event.metaKey || event.ctrlKey || event.altKey) return
    const tag = event.target?.tagName
    if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || event.target?.isContentEditable) return
    const rtl = readMode === 'rtl'
    if (event.key === 'ArrowRight') {
      event.preventDefault()
      stepPage(rtl ? -1 : 1)
    } else if (event.key === 'ArrowLeft') {
      event.preventDefault()
      stepPage(rtl ? 1 : -1)
    } else if (event.key === ' ') {
      event.preventDefault()
      stepPage(event.shiftKey ? -1 : 1)
    }
  }, { signal })

  document.addEventListener('visibilitychange', () => {
    if (document.hidden) reportProgress(true)
  }, { signal })

  signal.addEventListener('abort', () => {
    chapterController?.abort()
    disconnectObserver()
    reportProgress(true)
  }, { once: true })

  if (routes.length > 0) populateChapters(activeRouteIndex)
  return loadChapter('')
}

export async function openComicSources(root, mode, signal) {
  const base = `/modes/${encodeURIComponent(mode)}/comic`

  const checkBtn = button('检查书架更新', async () => {
    checkBtn.disabled = true
    try {
      const res = await api(`${base}/shelf/check-updates`, { method: 'POST', signal })
      if (signal.aborted) return
      const items = res?.items || []
      const updatedCount = items.filter(it => it.hasUpdate).length
      toast(updatedCount > 0 ? `检查完成：发现 ${updatedCount} 部漫画有更新` : '检查完成：书架暂无更新')
    } catch (err) {
      if (!signal.aborted) toast(err.message)
    } finally {
      checkBtn.disabled = false
    }
  })

  const refreshBtn = button('刷新', () => load())
  const heading = el('div', { class: 'heading row' },
    el('div', { class: 'row' }, button('返回', () => { location.hash = 'feed?' + new URLSearchParams({ mode }) }), el('h1', {}, '漫源管理')),
    el('div', { class: 'row' }, checkBtn, refreshBtn),
  )
  const content = el('div', { class: 'comic-sources' })
  root.replaceChildren(heading, content)

  const seenNoticeIds = new Set()
  const handledPromptIds = new Set()
  const openPanels = new Set()
  let activeDialog = null
  let activePromptRuns = 0
  let pollTimer = null
  let pollController = null
  let pollInFlight = false
  let schedulePromptPoll = () => {}

  function closeActiveDialogSilent() {
    if (!activeDialog) return
    const current = activeDialog
    activeDialog = null
    current.closeSilent()
  }

  function consumePromptNotices(notices) {
    const fresh = []
    for (const n of notices || []) {
      const key = n?.id || `${n?.sourceKey || ''}|${n?.title || ''}|${n?.message || ''}|${n?.createdAt || ''}`
      if (!key || seenNoticeIds.has(key)) continue
      seenNoticeIds.add(key)
      const text = formatPromptNotice(n)
      if (text) fresh.push(text)
    }
    if (!fresh.length) return ''
    const combined = fresh.join(' · ')
    toast(combined)
    return combined
  }

  function openPromptDialog(prompt) {
    if (!prompt?.id) return
    if (activeDialog?.id === prompt.id) return
    closeActiveDialogSilent()

    let closed = false
    let submitted = false
    const titleId = 'comic-prompt-title'
    const isSelect = prompt.kind === 'select'
    const titleText = prompt.title || (isSelect ? '请选择' : '请输入')
    const sourceBadge = prompt.sourceName || prompt.sourceKey
    const safeImg = safePromptImageUrl(prompt.imageDataUrl)

    const dialog = el('dialog', { class: 'comic-prompt-dialog', 'aria-labelledby': titleId })

    function teardown() {
      if (closed) return
      closed = true
      dialog.close?.()
      dialog.remove?.()
      if (activeDialog?.dialog === dialog) activeDialog = null
    }

    function sendReply(payload) {
      if (submitted) return
      submitted = true
      handledPromptIds.add(prompt.id)
      teardown()
      api(`${base}/prompts/${encodeURIComponent(prompt.id)}`, {
        method: 'POST',
        body: payload,
        signal,
      }).then(() => {
        if (activePromptRuns > 0 && !signal.aborted) schedulePromptPoll(50)
      }).catch(err => {
        if (!signal.aborted && err?.status !== 404) toast(err.message)
      })
    }

    dialog.addEventListener('close', () => {
      if (!closed) {
        closed = true
        dialog.remove?.()
        if (activeDialog?.dialog === dialog) activeDialog = null
      }
      if (!submitted) {
        sendReply({ value: '', index: 0, cancelled: true })
      }
    })

    const head = el('div', { class: 'row comic-prompt-head' },
      el('h1', { id: titleId }, titleText),
      sourceBadge && el('span', { class: 'comic-tag' }, sourceBadge),
    )
    dialog.append(head)

    if (prompt.message) {
      dialog.append(el('p', { class: 'muted comic-prompt-msg' }, prompt.message))
    }
    if (safeImg) {
      dialog.append(el('div', { class: 'comic-prompt-img-wrap' },
        el('img', { class: 'comic-prompt-img', src: safeImg, alt: '验证码' })))
    }

    if (isSelect) {
      const opts = Array.isArray(prompt.options) ? prompt.options : []
      const initIdx = Number.isInteger(prompt.initialIndex) && prompt.initialIndex >= 0 && prompt.initialIndex < opts.length
        ? prompt.initialIndex
        : 0
      const list = el('div', { class: 'comic-prompt-options' }, opts.map((opt, idx) => {
        const text = String(opt ?? '')
        const btn = el('button', {
          type: 'button',
          class: idx === initIdx ? 'comic-prompt-option active' : 'comic-prompt-option',
          autofocus: idx === initIdx,
          'aria-current': idx === initIdx ? 'true' : null,
          onclick: () => sendReply({ value: text, index: idx, cancelled: false }),
        }, text)
        return btn
      }))
      const cancelBtn = button('取消', () => sendReply({ value: '', index: 0, cancelled: true }))
      dialog.append(list, el('div', { class: 'row comic-prompt-actions' }, cancelBtn))
    } else {
      const input = el('input', {
        type: 'text',
        placeholder: '请输入…',
        autocomplete: 'off',
        autofocus: true,
        'aria-label': titleText,
      })
      const cancelBtn = button('取消', () => sendReply({ value: '', index: 0, cancelled: true }))
      const submitBtn = el('button', { type: 'submit', class: 'primary' }, '提交')
      const form = el('form', {
        class: 'comic-prompt-form',
        onsubmit(event) {
          event.preventDefault()
          sendReply({ value: input.value, index: 0, cancelled: false })
        },
      }, input, el('div', { class: 'row comic-prompt-actions' }, cancelBtn, submitBtn))
      dialog.append(form)
    }

    activeDialog = {
      id: prompt.id,
      dialog,
      closeSilent() {
        submitted = true
        teardown()
      },
    }
    root.append(dialog)
    dialog.showModal?.()
  }

  async function pollPrompts(finalPoll = false) {
    if (signal.aborted) return ''
    if (!finalPoll && pollInFlight) return ''
    if (!finalPoll) pollInFlight = true
    const ctrl = new AbortController()
    if (!finalPoll) pollController = ctrl
    const onAbort = () => ctrl.abort()
    signal.addEventListener('abort', onAbort, { once: true })
    try {
      const query = finalPoll ? '?drain=1' : ''
      const data = await api(`${base}/prompts${query}`, { signal: ctrl.signal })
      if (signal.aborted || ctrl.signal.aborted) return ''
      const noticeText = consumePromptNotices(data?.notices)
      if (!finalPoll) {
        const pending = Array.isArray(data?.prompts) ? data.prompts : []
        const next = pending.find(p => p?.id && !handledPromptIds.has(p.id))
        if (next) {
          openPromptDialog(next)
        } else if (activeDialog && !pending.some(p => p?.id === activeDialog.id)) {
          closeActiveDialogSilent()
        }
      }
      return noticeText
    } catch {
      return ''
    } finally {
      signal.removeEventListener('abort', onAbort)
      if (!finalPoll) {
        if (pollController === ctrl) pollController = null
        pollInFlight = false
      }
    }
  }

  async function withPromptBridge(fn) {
    activePromptRuns++
    let latestNotice = ''
    let active = true
    const runTick = async () => {
      if (!active || signal.aborted) return
      const shown = await pollPrompts(false)
      if (shown) latestNotice = shown
      if (active && !signal.aborted) {
        clearTimeout(pollTimer)
        pollTimer = setTimeout(runTick, PROMPT_POLL_MS)
      }
    }
    schedulePromptPoll = (delay = PROMPT_POLL_MS) => {
      if (!active || signal.aborted) return
      clearTimeout(pollTimer)
      pollTimer = setTimeout(runTick, delay)
    }
    schedulePromptPoll(PROMPT_POLL_MS)

    let result
    try {
      result = await fn()
    } finally {
      active = false
      activePromptRuns = Math.max(0, activePromptRuns - 1)
      if (activePromptRuns === 0) {
        clearTimeout(pollTimer)
        pollTimer = null
        pollController?.abort()
        pollController = null
        closeActiveDialogSilent()
        schedulePromptPoll = () => {}
      }
      const finalNotice = await pollPrompts(true)
      if (finalNotice) latestNotice = finalNotice
    }
    return { result, notice: latestNotice }
  }

  signal.addEventListener('abort', () => {
    clearTimeout(pollTimer)
    pollTimer = null
    pollController?.abort()
    pollController = null
    closeActiveDialogSilent()
  }, { once: true })

  function snapshotOpenPanels() {
    if (typeof content.querySelectorAll !== 'function') return
    openPanels.clear()
    for (const node of content.querySelectorAll('details[data-panel]')) {
      if (node.open && node.dataset?.panel) openPanels.add(node.dataset.panel)
    }
  }

  async function runAction(control, fn, successMsg, { promptBridge = false, onError } = {}) {
    if (control) control.disabled = true
    try {
      let result
      let notice = ''
      if (promptBridge) {
        const bridged = await withPromptBridge(fn)
        result = bridged.result
        notice = bridged.notice
      } else {
        result = await fn()
      }
      if (signal.aborted) return
      const msg = typeof successMsg === 'function' ? successMsg(result, notice) : successMsg
      if (msg && msg !== notice) toast(msg)
      await load()
    } catch (err) {
      onError?.(err)
      if (!signal.aborted) toast(err.message)
    } finally {
      if (control) control.disabled = false
    }
  }

  function renderInstalledSources(sources) {
    const section = el('section', { class: 'panel comic-section' },
      el('h2', {}, `已安装漫源 (${sources.length})`))
    if (!sources.length) {
      section.append(el('p', { class: 'muted' }, '尚未安装任何漫画源。请订阅下方的 Venera 源仓库，或直接输入 .js 漫源链接安装。'))
      return section
    }
    const list = el('div', { class: 'comic-source-list' })
    for (const s of sources) {
      const enabledBox = el('input', { type: 'checkbox', checked: Boolean(s.enabled) })
      enabledBox.addEventListener('change', () => runAction(enabledBox, () =>
        api(`${base}/sources/${encodeURIComponent(s.key)}`, {
          method: 'PUT',
          body: { enabled: enabledBox.checked },
          signal,
        }), enabledBox.checked ? `已启用 ${s.name || s.key}` : `已停用 ${s.name || s.key}`))

      const localBox = el('input', { type: 'checkbox', checked: Boolean(s.allowLocal) })
      localBox.addEventListener('change', () => runAction(localBox, () =>
        api(`${base}/sources/${encodeURIComponent(s.key)}`, {
          method: 'PUT',
          body: { allowLocal: localBox.checked },
          signal,
        }), localBox.checked ? '已允许访问本机/局域网' : '已关闭本机/局域网访问'))

      const removeBtn = button('卸载', () => {
        if (!confirm(`确定卸载漫画源「${s.name || s.key}」？`)) return
        runAction(removeBtn, () => api(`${base}/sources/${encodeURIComponent(s.key)}`, {
          method: 'DELETE',
          signal,
        }), `已卸载 ${s.name || s.key}`)
      })

      const netMode = normalizeNetworkMode(s.networkMode)
      const badges = [
        s.version && el('span', { class: 'comic-tag' }, `v${s.version}`),
        s.signedIn && el('span', { class: 'comic-tag active' }, '已登录'),
        s.allowLocal && el('span', { class: 'comic-tag' }, '允许局域网'),
        netMode === 'direct' && el('span', { class: 'comic-tag' }, '直连'),
        netMode === 'custom' && el('span', { class: 'comic-tag active', title: s.proxyUrl || '' }, '自定义代理'),
      ].filter(Boolean)

      const item = el('article', { class: 'comic-source-item' },
        el('div', { class: 'row comic-source-head' },
          el('div', { class: 'comic-source-title' },
            el('strong', {}, s.name || s.key),
            el('span', { class: 'muted' }, s.key),
            ...badges),
          el('div', { class: 'row' },
            el('label', { class: 'comic-check' }, enabledBox, '启用'),
            el('label', { class: 'comic-check', title: '允许连接 Komga / Kavita 等局域网自建书库' }, localBox, '允许局域网'),
            removeBtn)),
        s.description && el('p', { class: 'muted comic-desc' }, s.description),
        s.url && el('p', { class: 'muted comic-url' }, s.url),
      )

      item.append(renderSourceSettings(s))

      const rawSiteUrl = String(s.webLoginUrl || s.siteUrl || '').trim()
      const hasAuth = Boolean(s.hasAccount || s.hasAccountLogin || s.hasCookieLogin || s.hasWebLogin || s.signedIn)
      if (hasAuth || rawSiteUrl) {
        item.append(renderSourceAuth(s, rawSiteUrl, hasAuth))
      }
      list.append(item)
    }
    section.append(list)
    return section
  }

  function renderNetworkRouting(source) {
    const savedMode = normalizeNetworkMode(source.networkMode)
    let selectedMode = savedMode
    const sourceLabel = source.name || source.key

    const proxyInput = el('input', {
      type: 'text',
      value: source.proxyUrl || '',
      placeholder: 'http://127.0.0.1:7890 或 socks5://...',
      'aria-label': '自定义代理地址',
      autocorrect: 'off',
      autocapitalize: 'none',
      spellcheck: 'false',
      required: true,
    })
    const saveProxyBtn = el('button', { type: 'submit', class: 'primary' }, '保存')
    const customForm = el('form', {
      class: 'row comic-net-form',
      hidden: selectedMode !== 'custom',
      onsubmit(event) {
        event.preventDefault()
        const proxyUrl = proxyInput.value.trim()
        if (!proxyUrl) {
          toast('请输入代理地址（如 http://127.0.0.1:7890 或 socks5://...）')
          proxyInput.focus?.()
          return
        }
        runAction(saveProxyBtn, () => api(`${base}/sources/${encodeURIComponent(source.key)}`, {
          method: 'PUT',
          body: { networkMode: 'custom', proxyUrl },
          signal,
        }), `已保存 ${sourceLabel} 自定义代理`)
      },
    }, proxyInput, saveProxyBtn)

    const modeButtons = NETWORK_MODES.map(([id, text]) => {
      const btn = button(text, () => {
        if (id === 'custom') {
          selectedMode = 'custom'
          syncNetUI()
          proxyInput.focus?.()
          return
        }
        const prevMode = selectedMode
        selectedMode = id
        syncNetUI()
        runAction(btn, () => api(`${base}/sources/${encodeURIComponent(source.key)}`, {
          method: 'PUT',
          body: { networkMode: id, proxyUrl: '' },
          signal,
        }), id === 'direct' ? `${sourceLabel} 已切换为直连` : `${sourceLabel} 已切换为跟随全局`, {
          onError: () => {
            selectedMode = prevMode
            syncNetUI()
          },
        })
      })
      btn.dataset.netMode = id
      return btn
    })

    function syncNetUI() {
      for (const btn of modeButtons) {
        const active = btn.dataset.netMode === selectedMode
        btn.classList.toggle('active', active)
        btn.setAttribute('aria-pressed', String(active))
      }
      customForm.hidden = selectedMode !== 'custom'
    }
    syncNetUI()

    return el('div', { class: 'comic-net-box' },
      el('div', { class: 'row comic-setting-row' },
        el('span', {}, '网络路由'),
        el('div', { class: 'comic-net-modes', role: 'group', 'aria-label': '网络路由' }, ...modeButtons)),
      customForm,
    )
  }

  function renderSourceSettings(source) {
    const panelKey = `settings:${source.key}`
    const details = el('details', {
      class: 'comic-subpanel',
      'data-panel': panelKey,
      open: openPanels.has(panelKey),
    }, el('summary', {}, '源设置'))
    const body = el('div', { class: 'comic-settings-grid' })
    body.append(renderNetworkRouting(source))

    const schema = (source.settingsSchema || []).filter(field => field?.key)
    if (schema.length) {
      const customFields = el('div', { class: 'comic-settings-grid comic-settings-divider' })
      for (const field of schema) {
        if (field.type === 'callback') {
          const runBtn = button('执行', () => runAction(runBtn, () =>
            api(`${base}/sources/${encodeURIComponent(source.key)}`, {
              method: 'PUT',
              body: { callbackKey: field.key },
              signal,
            }), (_res, notice) => notice ? '' : `已执行「${field.title || field.key}」`, { promptBridge: true }))
          customFields.append(el('div', { class: 'row comic-setting-row' }, el('span', {}, field.title || field.key), runBtn))
          continue
        }
        const currentVal = source.settings && Object.prototype.hasOwnProperty.call(source.settings, field.key)
          ? source.settings[field.key]
          : field.default
        const saveSetting = (control, value) => runAction(control, () =>
          api(`${base}/sources/${encodeURIComponent(source.key)}`, {
            method: 'PUT',
            body: { settings: { [field.key]: value } },
            signal,
          }), `已保存「${field.title || field.key}」`)

        if (field.type === 'select') {
          const select = el('select', { 'aria-label': field.title || field.key },
            (field.options || []).map(opt => el('option', {
              value: opt.value,
              selected: String(currentVal ?? '') === String(opt.value),
            }, opt.text || opt.value)))
          select.addEventListener('change', () => saveSetting(select, select.value))
          customFields.append(el('label', { class: 'comic-setting-row' }, el('span', {}, field.title || field.key), select))
        } else if (field.type === 'switch') {
          const box = el('input', { type: 'checkbox', checked: Boolean(currentVal) })
          box.addEventListener('change', () => saveSetting(box, box.checked))
          customFields.append(el('label', { class: 'comic-setting-row comic-check' }, box, el('span', {}, field.title || field.key)))
        } else {
          const input = el('input', {
            type: 'text',
            value: currentVal != null ? String(currentVal) : '',
            'aria-label': field.title || field.key,
          })
          const saveBtn = el('button', { type: 'submit' }, '保存')
          const f = el('form', {
            class: 'row comic-setting-form',
            onsubmit(event) {
              event.preventDefault()
              saveSetting(saveBtn, input.value)
            },
          }, el('span', {}, field.title || field.key), input, saveBtn)
          customFields.append(f)
        }
      }
      body.append(customFields)
    }
    details.append(body)
    return details
  }

  function renderSourceAuth(source, rawSiteUrl, hasAuth) {
    const panelKey = `auth:${source.key}`
    const safeSiteUrl = safeHttpUrl(rawSiteUrl)
    const summaryText = hasAuth
      ? `账号与过盾验证（${source.signedIn ? '已登录' : '未登录'}）`
      : '过盾 / Cookie'
    const details = el('details', {
      class: 'comic-subpanel',
      'data-panel': panelKey,
      open: openPanels.has(panelKey),
    }, el('summary', {}, summaryText))
    const body = el('div', { class: 'comic-auth-box' })

    if (source.hasAccountLogin) {
      const user = el('input', { type: 'text', placeholder: '用户名 / 邮箱', required: true, autocomplete: 'username' })
      const pass = el('input', { type: 'password', placeholder: '密码', required: true, autocomplete: 'current-password' })
      const submit = el('button', { type: 'submit', class: 'primary' }, '账号登录')
      body.append(el('form', {
        class: 'row comic-inline-form',
        onsubmit(event) {
          event.preventDefault()
          runAction(submit, () => api(`${base}/sources/${encodeURIComponent(source.key)}/auth`, {
            method: 'POST',
            body: { action: 'login', username: user.value.trim(), password: pass.value },
            signal,
          }), (res, notice) => res?.message || (notice ? '' : `已登录 ${source.name || source.key}`), { promptBridge: true })
        },
      }, user, pass, submit))
    }

    if (source.hasCookieLogin || source.hasAccount || source.hasWebLogin || rawSiteUrl) {
      if (safeSiteUrl) {
        body.append(el('div', { class: 'row' },
          el('a', {
            class: 'comic-link-btn',
            href: safeSiteUrl,
            target: '_blank',
            rel: 'noopener noreferrer',
          }, '打开源站点 ↗'),
          el('span', { class: 'muted comic-url' }, safeSiteUrl)))
      }
      body.append(el('p', { class: 'muted comic-auth-guide' },
        '浏览器无法跨域读取第三方站点 Cookie。请先打开源站点完成过盾或登录，再粘贴 Cookie 或 DevTools 的「Copy as cURL」（支持自动提取 Cookie 与 User-Agent）。'))
      const cookieInput = el('textarea', {
        rows: 3,
        placeholder: '粘贴浏览器 Cookie（key=value; ...）或 DevTools「Copy as cURL」命令（自动提取 Cookie 与 User-Agent）',
        required: true,
        spellcheck: 'false',
      })
      const submit = el('button', { type: 'submit' }, '导入 Cookie / cURL')
      body.append(el('form', {
        class: 'comic-cookie-form',
        onsubmit(event) {
          event.preventDefault()
          const cookie = cookieInput.value.trim()
          if (!cookie) return
          runAction(submit, async () => {
            const res = await api(`${base}/sources/${encodeURIComponent(source.key)}/auth`, {
              method: 'POST',
              body: { action: 'cookie', url: rawSiteUrl, cookie },
              signal,
            })
            cookieInput.value = ''
            return res
          }, res => res?.message || `已导入 ${source.name || source.key} Cookie`)
        },
      }, cookieInput, el('div', { class: 'row' }, submit)))
    }

    if (source.signedIn) {
      const logoutBtn = button('退出登录', () => runAction(logoutBtn, () =>
        api(`${base}/sources/${encodeURIComponent(source.key)}/auth`, {
          method: 'POST',
          body: { action: 'logout' },
          signal,
        }), res => res?.message || `已退出 ${source.name || source.key}`))
      body.append(el('div', { class: 'row' }, logoutBtn))
    }

    details.append(body)
    return details
  }

  function renderRepos(repos, installedKeys) {
    const urlInput = el('input', {
      type: 'url',
      required: true,
      placeholder: '输入 Venera 源仓库 index.json 链接…',
      'aria-label': 'Venera 源仓库地址',
    })
    const addBtn = el('button', { type: 'submit', class: 'primary' }, '订阅仓库')
    const addForm = el('form', {
      class: 'row comic-inline-form',
      onsubmit(event) {
        event.preventDefault()
        const url = urlInput.value.trim()
        if (!url) return
        runAction(addBtn, async () => {
          await api(`${base}/repos`, { method: 'POST', body: { url }, signal })
          urlInput.value = ''
        }, '已订阅漫画源仓库')
      },
    }, urlInput, addBtn)

    const section = el('section', { class: 'panel comic-section' },
      el('h2', {}, `漫源仓库 (${repos.length})`),
      addForm,
    )

    for (const repo of repos) {
      const refreshRepoBtn = button('刷新', () => runAction(refreshRepoBtn, () =>
        api(`${base}/repos/refresh`, { method: 'POST', body: { url: repo.url }, signal }),
        `已刷新仓库 ${repo.name || repo.url}`))
      const deleteRepoBtn = button('删除', () => {
        if (!confirm(`确定取消订阅仓库「${repo.name || repo.url}」？`)) return
        runAction(deleteRepoBtn, () => api(`${base}/repos?url=${encodeURIComponent(repo.url)}`, {
          method: 'DELETE',
          signal,
        }), '已删除仓库')
      })

      const updated = repo.updatedAt ? new Date(repo.updatedAt).toLocaleString() : ''
      const entries = repo.sources || []
      const listEl = el('div', { class: 'comic-repo-sources' })

      function drawEntries(keyword = '') {
        const kw = keyword.trim().toLowerCase()
        const matched = kw
          ? entries.filter(e => [e.name, e.key, e.description].some(v => String(v || '').toLowerCase().includes(kw)))
          : entries
        listEl.replaceChildren(...matched.map(entry => {
          const installed = installedKeys.has(entry.key)
          const installBtn = button(installed ? '更新/重装' : '安装', () => runAction(installBtn, () =>
            api(`${base}/sources`, {
              method: 'POST',
              body: { url: entry.url, repoUrl: repo.url, allowLocal: false },
              signal,
            }), `已安装 ${entry.name || entry.key}`), installed ? '' : 'primary')
          return el('div', { class: 'row comic-repo-entry' },
            el('div', { class: 'comic-source-title' },
              el('strong', {}, entry.name || entry.key),
              entry.version && el('span', { class: 'comic-tag' }, `v${entry.version}`),
              entry.description && el('span', { class: 'muted' }, entry.description)),
            installBtn)
        }))
        if (!matched.length) listEl.append(el('p', { class: 'muted' }, '没有匹配的漫源'))
      }
      drawEntries()

      const filterInput = entries.length > 6
        ? el('input', {
            type: 'search',
            placeholder: `筛选此仓库中的 ${entries.length} 个漫源…`,
            'aria-label': '筛选仓库漫源',
            oninput: e => drawEntries(e.target.value),
          })
        : null

      const card = el('article', { class: 'comic-repo-card' },
        el('div', { class: 'row comic-source-head' },
          el('div', { class: 'comic-source-title' },
            el('strong', {}, repo.name || repo.url),
            updated && el('span', { class: 'muted' }, `更新于 ${updated}`)),
          el('div', { class: 'row' }, refreshRepoBtn, deleteRepoBtn)),
        el('p', { class: 'muted comic-url' }, repo.url),
        filterInput,
        listEl,
      )
      section.append(card)
    }
    return section
  }

  function renderDirectInstall() {
    const urlInput = el('input', {
      type: 'url',
      required: true,
      placeholder: '输入单个 Venera 漫源 .js 文件直链…',
      'aria-label': '漫源 .js 地址',
    })
    const allowLocal = el('input', { type: 'checkbox' })
    const submitBtn = el('button', { type: 'submit', class: 'primary' }, '安装漫源')
    const form = el('form', {
      class: 'comic-direct-form',
      onsubmit(event) {
        event.preventDefault()
        const url = urlInput.value.trim()
        if (!url) return
        runAction(submitBtn, async () => {
          await api(`${base}/sources`, {
            method: 'POST',
            body: { url, allowLocal: allowLocal.checked },
            signal,
          })
          urlInput.value = ''
          allowLocal.checked = false
        }, '漫源安装成功')
      },
    },
      el('div', { class: 'row comic-inline-form' }, urlInput, submitBtn),
      el('label', { class: 'comic-check muted' }, allowLocal, '允许访问本机/局域网地址（用于 Komga / Kavita 等自建漫画服务器）'),
    )
    return el('section', { class: 'panel comic-section' },
      el('h2', {}, '通过 .js 直链安装'),
      form,
    )
  }

  async function load() {
    snapshotOpenPanels()
    refreshBtn.disabled = true
    content.replaceChildren(el('p', { class: 'muted status' }, '正在加载漫源配置…'))
    try {
      const data = await api(`${base}/sources`, { signal })
      if (signal.aborted) return
      const sources = data?.sources || []
      const repos = data?.repos || []
      const installedKeys = new Set(sources.map(s => s.key))
      content.replaceChildren(
        renderInstalledSources(sources),
        renderRepos(repos, installedKeys),
        renderDirectInstall(),
      )
    } catch (err) {
      if (!signal.aborted) {
        content.replaceChildren(el('div', { class: 'panel problem', role: 'alert' },
          el('p', {}, err.message),
          button('重试', () => load(), 'primary')))
      }
    } finally {
      refreshBtn.disabled = false
    }
  }

  return load()
}
