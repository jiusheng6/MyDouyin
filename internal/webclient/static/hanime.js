// Local means this web server's own network, never the phone's browser.
export const hanimeModes = ['hanime', 'hanime_remote']
export const isHanime = id => hanimeModes.includes(id)
export const hanimeLabel = id => id === 'hanime_remote' ? '远程' : '本地'
export const hanimeOption = (mode, compact) => (compact ? 'H1·' : 'HAnime1 · ') + hanimeLabel(mode)

export function hanimeRoute(available, requested) {
  return isHanime(requested) && available.has(requested)
    ? requested : hanimeModes.find(id => available.has(id))
}

export function hanimeLink(url, mode) {
  if (!isHanime(mode) || url.protocol !== 'https:' || url.username || url.password || url.port ||
      !['hanime1.me','www.hanime1.me'].includes(url.hostname) || url.pathname !== '/watch') return
  const id = url.searchParams.get('v')
  if (/^[1-9][0-9]{0,14}$/.test(id || '')) return {mode, id}
}

export function routeControl(el, available, current, link) {
  const nav = el('nav', {class:'ha-route', 'aria-label':'HAnime1 播放线路'})
  for (const mode of hanimeModes) {
    const label = hanimeLabel(mode)
    nav.append(available.has(mode)
      ? el('a', {href:link(mode), 'aria-current':mode === current ? 'page' : null}, label)
      : el('span', {'aria-disabled':'true', title:label+'线路未配置'}, label))
  }
  const hint = current === 'hanime_remote' ? '使用独立远程出口' : '使用当前网页服务器的网络'
  return el('div',{class:'row ha-routes'},nav,el('small',{class:'muted'}, hint+' · 仅限成人'))
}
