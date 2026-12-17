import {button, el} from './ui.js'

const limit = 8

export function shortcuts(entries, active) {
  const top = entries.slice(0, limit)
  const current = entries.findIndex(entry => entry.id === active)
  if (current >= limit) top[limit - 1] = entries[current]
  return top
}

export function matchingPlatforms(entries, query) {
  const term = query.trim().toLowerCase()
  return entries.filter(({id, label}) => label.toLowerCase().includes(term) || id.toLowerCase().includes(term))
}

function platformLink({id, label, href, src, title}, active) {
  const selected = id === active
  return el('a', {href, title: title || label, 'data-mode': id,
    class: selected ? 'active' : '', 'aria-current': selected ? 'page' : null},
    el('img', {src, alt: '', width: 26, height: 26, loading: 'lazy'}), el('span', {}, label))
}

function openPicker(entries, active) {
  const search = el('input', {type: 'search', placeholder: '搜索平台名称或 ID', 'aria-label': '搜索平台名称或 ID', autofocus: true})
  const results = el('div', {class: 'platform-results'})
  const dialog = el('dialog', {class: 'platform-picker', 'aria-labelledby': 'platform-title', closedby: 'any'},
    el('div', {class: 'row heading'}, el('h2', {id: 'platform-title'}, '全部平台'), button('关闭', () => dialog.close())),
    search, results)
  const filter = () => {
    const matches = matchingPlatforms(entries, search.value)
    results.replaceChildren(...matches.map(entry => platformLink(entry, active)))
    if (!matches.length) results.append(el('p', {role: 'status'}, '没有匹配的平台'))
    results.scrollTop = 0
  }
  search.oninput = filter
  results.onclick = event => {
    if (event.target.closest('a')) dialog.close()
  }
  dialog.onclose = () => dialog.remove()
  filter()
  document.body.append(dialog)
  dialog.showModal()
  return dialog
}

export function platformNavigation(nav, entries, logout) {
  const links = el('div', {class: 'platform-links'})
  nav.append(links)
  let current, dialog
  if (entries.length > limit) {
    const all = button('全部平台', () => { dialog = openPicker(entries, current) }, 'platform-all')
    all.setAttribute('aria-haspopup', 'dialog')
    nav.append(all)
  }
  return active => {
    if (dialog?.open) dialog.close()
    current = active
    links.replaceChildren(...shortcuts(entries, active).map(entry => platformLink(entry, active)))
    if (logout) links.append(logout)
    links.querySelector('.active')?.scrollIntoView?.({block: 'nearest', inline: 'nearest'})
  }
}
