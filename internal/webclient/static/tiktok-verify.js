import { api, button, el, toast } from './ui.js'

// A blank reply alone is inconclusive. Leave the comment retry available
// and only recommend verification when TikTok actually requested it.
export const canVerifyTikTok = error => error.code === 'tiktok_verification'

// The server supplies just the visible verification panel. Map the user's
// actual pointer positions to this frame, never to the surrounding page.
function gestures(image, send) {
  let drag
  const clear = () => { drag = null }
  function point(event) {
    const rect = image.getBoundingClientRect()
    const x = (event.clientX - rect.left) / rect.width
    const y = (event.clientY - rect.top) / rect.height
    return x >= 0 && x <= 1 && y >= 0 && y <= 1 ? { x, y } : null
  }
  image.oncontextmenu = event => event.preventDefault()
  image.onpointerdown = event => {
    if (!event.isPrimary || event.button !== 0 || drag) return clear()
    const start = point(event)
    if (!start) return
    event.preventDefault()
    image.setPointerCapture(event.pointerId)
    drag = { id: event.pointerId, x: event.clientX, y: event.clientY, points: [start] }
  }
  image.onpointermove = event => {
    if (drag?.id !== event.pointerId) return
    const p = point(event)
    if (!p) return clear()
    if (drag.points.length === 1 && Math.hypot(event.clientX - drag.x, event.clientY - drag.y) < 3) return
    // Bound long strokes without manufacturing intermediate movements.
    if (drag.points.length >= 63) drag.points = drag.points.filter((_, i) => i % 2 === 0)
    drag.points.push(p)
  }
  image.onpointerup = event => {
    if (drag?.id !== event.pointerId) return
    const { points, x, y } = drag
    clear()
    const end = point(event)
    if (!end) return
    if (points.length > 1 || Math.hypot(event.clientX - x, event.clientY - y) >= 3) points.push(end)
    send(points)
  }
  image.onpointercancel = image.onlostpointercapture = clear
  return clear
}

export function tiktokCommentButton(signal, reload, id, error) {
  // Preserve the exact decimal string. TikTok IDs exceed JS integer precision.
  const videoId = typeof id === 'string' && /^[1-9]\d{0,19}$/.test(id) ? id : ''
  const check = error.code === 'tiktok_empty_response' && !!videoId
  if (!check && !canVerifyTikTok(error)) return null
  return verificationButton(signal, reload, 'primary', videoId, check)
}

export function tiktokVerificationButton(signal, reload, style = 'primary') {
  return verificationButton(signal, reload, style)
}

function verificationButton(signal, reload, style, videoId, check) {
  return button(check ? '在服务器检查评论' : '服务器人工验证', () => {
    if (signal.aborted) return
    if (location.protocol !== 'https:') return toast('请通过 HTTPS 打开本站后再验证。')
    openVerification(signal, reload, videoId)
  }, style)
}

// No actionable image is not evidence that verification succeeded (or that
// one was required). Only display reasons understood by this client.
function waitingMessage({ reason, httpStatus }) {
  switch (reason) {
    case 'loading':
      return '服务器浏览器还在加载 TikTok 官网，请稍后刷新画面。'
    case 'ready':
      return '服务器上的 TikTok 页面已加载，当前没有显示可操作的验证。即使接口要求验证，页面也可能没有弹窗。可稍后刷新画面，或返回重试，以重试结果为准，无需反复验证。'
    case 'login':
      return 'TikTok 官网提示登录。请先在 Windows 客户端检查对这台服务器的账号授权。'
    case 'comments_open':
      return 'TikTok 官网已显示评论。请返回并重试加载评论。'
    case 'comments_missing':
      return '未看到评论入口或验证。可稍后刷新画面，或返回重试。'
    case 'limited':
      return '部分官网资源加载受限，页面尚未就绪。请稍后刷新画面，或检查服务器网络。'
    case 'network':
      return '服务器连接 TikTok 官网失败或超时。请检查服务器网络后重试。'
    case 'http_error': {
      const code = Number.isInteger(httpStatus) && httpStatus >= 400 && httpStatus < 600 ? ' ' + httpStatus : ''
      return 'TikTok 官网返回 HTTP 错误' + code + '，暂时无法显示验证区域。请稍后再试。'
    }
    default:
      return 'TikTok 当前没有显示可操作的验证。可稍后刷新画面，或返回重试。是否通过以重新加载结果为准。'
  }
}

function openVerification(signal, reload, videoId) {
  const scope = new AbortController()
  const endpoint = '/auth/tiktok/browser'
  const status = el('p', { role: 'status' })
  const image = el('img', { alt: 'TikTok 官方验证区域', draggable: 'false', hidden: true })
  const refresh = button('刷新画面', () => request(lease ? 'refresh' : 'start'))
  const done = button('完成并返回', () => request('finish'), 'primary')
  const account = el('a', { href: '#accounts?mode=tiktok', hidden: true, onclick: close }, '检查 TikTok 授权')
  let attempted = false
  const comments = button('打开该视频评论', () => {
    if (busy || !lease || comments.hidden || attempted || !videoId) return
    attempted = true
    request('open_comments', { videoId })
  })
  comments.hidden = true
  const dialog = el('dialog', { class: 'pref-dialog tt-verify', 'aria-labelledby': 'tt-verify-title' },
    el('div', { class: 'row' }, el('h2', { id: 'tt-verify-title' }, videoId ? 'TikTok 评论检查' : 'TikTok 服务器验证'), button('关闭', close)),
    el('p', { class: 'muted' }, '仅显示服务器浏览器中出现的 TikTok 官方验证区域。请本人操作，无需输入密码。此窗口独占会话，有效期 5 分钟。'),
    image, status, el('div', { class: 'row tt-verify-tools' }, refresh, done, account, comments))
  let lease = '', frame = '', busy = false, expiry
  const resetDrag = gestures(image, points => {
    if (!busy && frame) request('gesture', { frame, points })
  })

  function clearFrame() {
    resetDrag()
    frame = ''
    image.hidden = true
    image.removeAttribute('src')
  }
  function release(id) {
    if (id) api(endpoint, { method: 'POST', body: { action: 'cancel', lease: id }, keepalive: true }).catch(() => {})
  }
  function close() {
    if (scope.signal.aborted) return
    scope.abort()
    clearTimeout(expiry)
    clearFrame()
    dialog.close()
    dialog.remove()
    release(lease)
    lease = ''
  }
  async function request(action, extra) {
    if (busy || scope.signal.aborted) return
    busy = refresh.disabled = done.disabled = true
    comments.hidden = true
    account.hidden = true
    done.hidden = false
    resetDrag()
    dialog.setAttribute('aria-busy', 'true')
    status.textContent = action === 'open_comments' ? '正在服务器打开该视频评论…'
      : action === 'finish' ? '正在结束验证会话…' : '正在读取验证画面…'
    try {
      // If closed during start, release the late lease as soon as it arrives.
      const result = await api(endpoint, {
        method: 'POST', body: { action, ...(lease && { lease }), ...extra },
        signal: action === 'start' ? undefined : scope.signal,
      })
      if (scope.signal.aborted) {
        if (action === 'start') release(result.lease)
        return
      }
      if (result.state === 'closed') {
        lease = ''
        close()
        if (action === 'finish') {
          if (!signal.aborted) await reload()
        } else toast('验证会话已结束，请重新打开。')
        return
      }
      if (action === 'start') {
        if (!result.lease || typeof result.lease !== 'string') throw new Error('无法开启验证会话，请重试。')
        lease = result.lease
        expiry = setTimeout(() => {
          close()
          toast('验证会话已到期，可重新打开。')
        }, 5 * 60 * 1000)
      }
      if (result.state === 'waiting') {
        clearFrame()
        done.textContent = '返回并重试'
        account.hidden = result.reason !== 'login'
        done.hidden = !account.hidden
        status.textContent = waitingMessage(result)
        if (videoId && !attempted && account.hidden && result.httpStatus !== 401 && result.reason !== 'comments_open') {
          comments.hidden = false
          status.textContent += ' 点击「打开该视频评论」后，服务器会访问 TikTok 上的当前视频并打开评论区。'
        }
        return
      }
      if (result.state !== 'challenge' || !result.frame || typeof result.frame !== 'string' ||
          typeof result.image !== 'string' || !result.image.startsWith('data:image/jpeg;base64,')) {
        throw new Error('验证画面无效，请刷新。')
      }
      image.src = result.image
      await image.decode()
      if (scope.signal.aborted) return
      frame = result.frame
      image.hidden = false
      done.textContent = '完成并返回'
      status.textContent = '按图中提示点击或拖动，松开后更新画面。完成后返回重试原请求。'
    } catch (err) {
      if (scope.signal.aborted) return
      // The previous frame might already have been consumed. Never resend input.
      clearFrame()
      status.textContent = err.name === 'EncodingError' ? '验证画面加载失败，请刷新。' : err.message
      account.hidden = err.code !== 'need_login' && err.code !== 'tiktok_browser_login'
      done.hidden = !account.hidden
      if (err.status === 410) {
        lease = ''
        clearTimeout(expiry)
      }
    } finally {
      busy = refresh.disabled = false
      refresh.textContent = lease ? '刷新画面' : '重新打开'
      done.disabled = !lease
      dialog.removeAttribute('aria-busy')
    }
  }

  dialog.addEventListener('cancel', close)
  dialog.addEventListener('close', close)
  signal.addEventListener('abort', close, { signal: scope.signal })
  window.addEventListener('pagehide', close, { signal: scope.signal })
  document.body.append(dialog)
  dialog.showModal()
  request('start')
}
