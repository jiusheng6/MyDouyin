import {api, button, el, toast} from './ui.js'

// Neither action opens the stream. In the web client the local list belongs to
// this installation, while website bookmarks belong to the PandaLive account.
export function pandaSaveButton(item, signal) {
  const id = item.id
  const saved = {site: item.extra?.pandaBookmarked, local: item.extra?.pandaLocal}
  const trigger = button('+', open, 'panda-save')
  trigger.setAttribute('aria-label', '管理关注与订阅')
  trigger.setAttribute('aria-haspopup', 'dialog')
  trigger.setAttribute('aria-expanded', 'false')
  function refresh() {
    const active = saved.site || saved.local
    trigger.title = [saved.site && '官网已关注', saved.local && '本地已订阅', '管理关注与订阅'].filter(Boolean).join(' · ')
    trigger.textContent = active ? '✓' : '+'
    trigger.classList.toggle('saved', Boolean(active))
  }
  // Also refresh the player behind the profile and the cached search page.
  window.addEventListener('panda-save-change', ({detail}) => {
    if (detail.id !== id) return
    saved[detail.kind] = detail.value
    // Navigation copies the tile into history.state. Carry the latest known
    // status into that copy, and still re-check before enabling a write.
    item.extra ??= {}
    item.extra[detail.kind === 'site' ? 'pandaBookmarked' : 'pandaLocal'] = detail.value
    refresh()
  }, {signal})
  refresh()
  return trigger

  function open() {
    if (signal.aborted || trigger.getAttribute('aria-expanded') === 'true') return
    const session = new AbortController()
    const menu = el('dialog', {class:'panda-save-menu','aria-label':'管理关注与订阅'})
    const close = () => menu.close()
    const cleanup = () => {
      session.abort()
      trigger.setAttribute('aria-expanded', 'false')
      menu.remove()
    }
    menu.addEventListener('close', cleanup, {once:true})
    menu.addEventListener('click', e => {
      const r = menu.getBoundingClientRect()
      if (e.target === menu && (e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom)) close()
    })
    for (const event of ['hashchange','resize']) window.addEventListener(event, close, {signal:session.signal})
    signal.addEventListener('abort', close, {signal:session.signal})
    const rows = [makeRow('site','PandaLive 官网'), makeRow('local','本地订阅')]
    const message = el('small', {role:'status', class:'muted'}, '本地订阅保存在当前服务器')
    menu.append(...rows.map(row => row.control), message)
    document.body.append(menu)
    menu.showModal()
    trigger.setAttribute('aria-expanded','true')
    const r = trigger.getBoundingClientRect()
    function position() {
      const x = Math.min(document.documentElement.clientWidth - menu.offsetWidth - 12, r.right - menu.offsetWidth)
      const y = r.bottom + menu.offsetHeight + 12 <= innerHeight ? r.bottom + 6 : r.top - menu.offsetHeight - 6
      menu.style.left = Math.max(12,x) + 'px'
      menu.style.top = Math.max(12,y) + 'px'
    }
    position()
    for (const row of rows) row.check()

    function makeRow(kind, title) {
      const site = kind === 'site'
      const label = el('strong')
      const control = button(title, activate)
      control.append(label)
      let state = 'loading'
      function set(next) {
        state = next
        control.disabled = next === 'loading' || next === 'writing'
        const labels = {loading:'查询中…', writing:'处理中…', login:'去登录', error:'重试',
          saved: site ? '✓ 已关注' : '✓ 已订阅', empty: site ? '关注' : '添加'}
        label.textContent = labels[next]
        control.classList.toggle('saved', next === 'saved')
      }
      async function request(want) {
        const read = want === undefined
        set(read ? 'loading' : 'writing')
        const action = site ? 'panda_bookmark_' + (read ? 'status' : want ? 'add' : 'remove')
          : read ? 'panda_local_status' : 'follow'
        try {
          const result = await api('/play/interact', {method:'POST', signal:read ? session.signal : signal,
            body:{source:'live', id, action, on:want}})
          if (signal.aborted || (read && session.signal.aborted)) return
          if (!result?.canFollow || typeof result.followed !== 'boolean' || (!read && result.followed !== want)) {
            throw new Error('无法确认' + title + '状态，请重新检查')
          }
          const value = result.followed
          window.dispatchEvent(new CustomEvent('panda-save-change',{detail:{id,kind,value}}))
          set(value ? 'saved' : 'empty')
          if (!read) {
            close()
            toast(site ? (value ? '已加入 PandaLive 官网关注' : '已取消 PandaLive 官网关注')
              : (value ? '已加入本地订阅' : '已移除本地订阅'))
          }
        } catch (err) {
          if (session.signal.aborted || signal.aborted) return
          const login = site && (err.code === 'need_login' || err.status === 401)
          set(login ? 'login' : 'error')
          message.textContent = login ? '官网关注需要登录，本地订阅可单独使用' : err.message
          position()
        }
      }
      function activate() {
        if (state === 'login') { close(); location.hash = '#accounts?mode=live'; return }
        if (state === 'error') { request(); return }
        if (state !== 'saved' && state !== 'empty') return
        const remove = state === 'saved'
        if (remove && !window.confirm(site ? '取消在 PandaLive 官网关注这位主播？本地订阅会保留。'
          : '移除本地订阅？PandaLive 官网关注会保留。')) return
        request(!remove)
      }
      return {control, check:() => request()}
    }
  }
}
