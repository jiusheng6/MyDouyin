// Read only the signed-in viewer's visible following section. Never accept
// arbitrary authors on the For You feed, suggestions or "people you may know".
const here = () => location.origin === 'https://www.tiktok.com' &&
  /^\/following\/?$/.test(location.pathname)
const visible = el => {
  if (!el || el.closest('[hidden], [aria-hidden=true]')) return false
  if (el.checkVisibility && !el.checkVisibility({opacityProperty:true,visibilityProperty:true})) return false
  const r = el.getBoundingClientRect()
  const style = getComputedStyle(el)
  return r.width > 0 && r.height > 0 && style.visibility === 'visible' && style.opacity !== '0'
}
const any = selector => [...document.querySelectorAll(selector)].some(visible)
const handleOf = link => {
  if (!link || link.origin !== location.origin || !visible(link)) return ''
  return /^\/@([\w.]{1,32})\/?$/.exec(link.pathname)?.[1] || ''
}
const read = () => {
  if (!here()) return {state:'unavailable'}
  if (any('#captcha-container,#captcha_container,#captcha,#verifycenter,#captcha-verify-container-main-page,.captcha_verify_container')) return {state:'verification'}
  if (any('[data-e2e="top-login-button"],[data-e2e="nav-login-button"],[data-e2e="login-modal"]')) return {state:'login'}
  let user
  try {
    const el = document.getElementById('__UNIVERSAL_DATA_FOR_REHYDRATION__')
    user = JSON.parse(el.textContent).__DEFAULT_SCOPE__['webapp.app-context'].user
  } catch {}
  const nav = document.querySelector('a[data-e2e="nav-profile"], [data-e2e="nav-profile"] a[href], a[data-e2e="profile-icon"]')
  const handle = user?.uniqueId || user?.unique_id || handleOf(nav)
  const secUid = user?.secUid || user?.sec_uid || ''
  if (!handle && !secUid) return {state:'unavailable'}

  const accounts = new Map()
  const ready = () => ({state:'ready',handle,secUid,accounts:[...accounts.values()]})
  const collect = section => {
    if (!visible(section)) return
    const anchors = section.matches('a') ? [section] : section.querySelectorAll('a[href]')
    for (const a of anchors) {
      if (accounts.size >= 50) break
      if (a.closest('[data-e2e*="suggest"],[data-e2e*="recommend"],[data-e2e="card-followbutton"]') ||
          (a.closest('li') || a).querySelector('[data-e2e="card-followbutton"]')) continue
      const id = handleOf(a)
      if (!id || accounts.has(id.toLowerCase()) || id.toLowerCase() === handle.toLowerCase()) continue
      const desc = a.querySelector('[data-e2e="following-user-desc"]')?.textContent.trim().replace(/^@/,'')
      if (desc && desc.toLowerCase() !== id.toLowerCase()) continue
      const img = a.querySelector('img[data-e2e="following-user-avatar"],[data-e2e="following-user-avatar"] img') || a.querySelector('img')
      const name = a.querySelector('[data-e2e="following-user-title"],[data-e2e*="nickname"]')?.textContent?.trim().slice(0,80)
      accounts.set(id.toLowerCase(),{handle:id,name:name || id,avatar:(img?.currentSrc || img?.src || '').slice(0,1024)})
    }
  }
  // The current sidebar labels only the heading with following-accounts.
  // Read the marked links themselves, never neighbouring suggested creators.
  const rows = document.querySelectorAll('a[data-e2e="following-user-button"][href^="/@"]')
  if (rows.length) {
    for (const row of rows) {
      if (accounts.size >= 50) break
      collect(row)
    }
    return ready()
  }
  for (const section of document.querySelectorAll(
    '[data-e2e="following-accounts"],[data-e2e="following-accounts-item"],[data-e2e="following-accounts-list"],[data-e2e="following-list-item"]')) collect(section)
  // Some versions only label this part of the sidebar with a heading.
  const label = /^(Following accounts|关注的账号|已关注的账号|正在关注的账号|關注的帳號|正在關注的帳號|フォロー中のアカウント|팔로잉 계정)$/i
  for (const heading of document.querySelectorAll(':is(nav,aside,[role="navigation"]) :is(h2,h3,h4,p,[role="heading"])')) {
    if (heading.matches('[data-e2e="following-accounts"]') || !visible(heading) || !label.test(heading.textContent.trim())) continue
    const list = heading.nextElementSibling
    if (list?.matches('ul,ol,[role="list"]') && !list.querySelector('h2,h3,h4,[role="heading"]')) collect(list)
  }
  return ready()
}
let result = read()
// The sidebar can hydrate several seconds after the app shell. Recheck the
// current viewer, origin and login/verification state on every attempt.
for (let i=0; i<20 && here() && (result.state === 'unavailable' || result.accounts?.length === 0); i++) {
  await new Promise(resolve => setTimeout(resolve,250))
  result = read()
}
return result
