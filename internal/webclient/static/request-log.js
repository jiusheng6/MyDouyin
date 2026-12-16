import { api, button, el } from './ui.js'

const platforms = { tiktok: 'TikTok', youtube: 'YouTube', live: '聚合直播', douyin: '抖音', pandalive: 'PandaLive' }
const actions = {
  foryou: '推荐', following_users: '关注列表', following: '关注作品', live: '直播', author: '作者主页',
  feed: '内容列表', detail: '详情', comments: '评论', replies: '评论回复',
}
const errors = {
  tiktok_browser_login: '官网关注页提示登录，现有授权已保留，请在账号页重新检查',
  tiktok_browser: '服务器浏览器异常', tiktok_empty_response: '上游返回空响应', tiktok_html_response: '上游返回了网页',
  tiktok_verification: '需要人工验证', tiktok_verifying: '正在验证', tiktok_rate_limited: '请求受限',
  bad_request: '请求参数有误', not_found: '未找到内容', unsupported: '暂不支持', need_login: '需登录平台',
  need_proxy: '请检查代理', need_companion: '需要桌面伴侣', need_verify: '需要验证',
  upstream: '上游请求失败', timeout: '请求超时',
}
const followingReasons = {
  account_unverified: '尚未核实当前账号，请在账号页重新检查',
  page_unavailable: '无法打开官网关注页', session_unconfirmed: '无法确认服务器会话',
  session_changed: '官网会话已变更', page_unrecognized: '无法识别官网关注页',
  account_hidden: '关注页未显示可核对的账号信息', account_mismatch: '官网账号与授权账号不一致',
  account_unconfirmed: '无法确认官网和服务器使用同一账号', list_missing: '已核对账号，但官网页面未显示可读取的关注名单',
}
const clock = new Intl.DateTimeFormat('zh-CN', {
  month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23',
})

function failed(entry) {
  return entry.status >= 400 || entry.upstreamStatus >= 400 || !!entry.code
}

function requestRow(entry) {
  const [platform, action] = entry.route.split('.')
  const title = entry.route === 'pandalive.following' ? '我的关注' : actions[action]
  const details = []
  if (Number.isSafeInteger(entry.itemCount) && entry.itemCount >= 0) details.push(`返回 ${entry.itemCount} 条`)
  if (entry.upstreamStatus) details.push('上游 HTTP ' + entry.upstreamStatus)
  if (entry.code) details.push(Object.hasOwn(errors, entry.code) ? `${errors[entry.code]} (${entry.code})` : '请求异常')
  if (Object.hasOwn(followingReasons, entry.reason)) details.push(followingReasons[entry.reason])
  if (entry.pageReady != null) details.push(entry.pageReady ? '页面已就绪' : '页面就绪未确认')
  if (entry.signatureSeen != null) details.push(entry.signatureSeen ? '已观察到签名参数' : '未观察到签名参数')
  return el('li', {},
    el('time', { class: 'muted' }, clock.format(new Date(entry.time))),
    el('strong', {}, platforms[platform] || '其他平台', ' · ', title || '其他请求',
      entry.method === 'GET' ? el('small', { class: 'muted' }, ' GET') : null),
    el('span', { class: failed(entry) ? 'request-error' : '' }, '本站 HTTP ' + entry.status),
    el('span', { class: 'request-duration' }, entry.durationMs + ' ms'),
    details.length ? el('span', { class: 'muted request-detail' }, details.join(' · ')) : null)
}

export async function requestLog(root, signal) {
  let items = []
  const refresh = button('刷新日志', load)
  const filter = el('select', { 'aria-label': '筛选请求', onchange: render },
    el('option', { value: '' }, '全部请求'), el('option', { value: 'error' }, '仅异常'),
    el('option', { value: 'tiktok' }, '仅 TikTok'))
  const status = el('span', { role: 'status', class: 'muted' })
  const list = el('ol', { role: 'list', 'aria-label': '最近完成的请求' })
  const limit = el('span', {}, '最近的请求摘要')
  root.append(el('section', { class: 'request-log' },
    el('div', { class: 'row heading' }, el('h1', {}, '请求日志'),
      el('a', { href: '#settings', class: 'settings-link' }, '返回设置')),
    el('p', { class: 'muted' }, '只记录列表、详情和评论等读取请求。所有登录本站的设备均可查看。服务器仅在内存中保留',
      limit, '，重启后清空。日志不含登录凭据、请求参数或正文。'),
    el('div', { class: 'panel' }, el('div', { class: 'row' }, filter, refresh, status), list)))

  function render() {
    const rows = items.filter(item => filter.value === 'error' ? failed(item)
      : filter.value !== 'tiktok' || item.route.startsWith('tiktok.'))
    status.textContent = rows.length ? `${rows.length} 条 · 本机时间，最新在前`
      : items.length ? '没有符合条件的请求' : '暂无记录，请先访问平台内容，再刷新日志。'
    list.replaceChildren(...rows.map(requestRow))
  }

  async function load() {
    if (refresh.disabled || signal.aborted) return
    refresh.disabled = filter.disabled = true
    status.textContent = '正在获取请求日志…'
    try {
      const data = await api('/diagnostics/requests', { signal, cache: 'no-store' })
      if (signal.aborted) return
      if (!Array.isArray(data?.items)) throw new Error()
      if (Number.isInteger(data.capacity)) limit.textContent = `最近 ${data.capacity} 条`
      items = data.items
      render()
    } catch (err) {
      if (signal.aborted) return
      items = []
      list.replaceChildren()
      if ([403, 404, 405].includes(err.status)) {
        status.textContent = err.status === 403 ? '请求日志需要启用站点密码并登录后查看。' : '当前服务器版本不支持请求日志。'
        refresh.hidden = filter.hidden = true
        return
      }
      status.textContent = '暂时无法获取日志，请稍后刷新。'
    } finally {
      refresh.disabled = filter.disabled = false
    }
  }
  await load()
}
