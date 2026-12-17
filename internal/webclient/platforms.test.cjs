// node --test internal/webclient/platforms.test.cjs
const test = require('node:test')
const assert = require('node:assert/strict')
const platforms = import('./static/platforms.js')

const top = ['pandalive', 'youtube', 'tiktok', 'tvbox', 'hanime', 'bili', 'douyin', 'live'].map(id => ({id, label: id}))
const entries = top.concat(Array.from({length: 200}, (_, i) => ({id: 'plugin_' + i, label: '频道' + i})))

test('short menus retain their order and do not duplicate the active platform', async () => {
  const {shortcuts} = await platforms
  for (const size of [0, 1, 5, 8]) {
    const few = top.slice(0, size)
    assert.deepEqual(shortcuts(few, 'hanime'), few)
  }
  assert.deepEqual(shortcuts(entries, 'tvbox'), top)
  assert.deepEqual(shortcuts(entries, null), top)
})

test('hundreds of plugins share one active slot without displacing the priority platforms', async () => {
  const {shortcuts} = await platforms
  for (const entry of [entries[8], entries.at(-1)]) {
    const links = shortcuts(entries, entry.id)
    assert.deepEqual(links, [...top.slice(0, 7), entry])
  }
  assert.deepEqual(shortcuts(entries, 'live'), top)
})

test('the picker searches all platform names and IDs and clearing the filter restores the order', async () => {
  const {matchingPlatforms} = await platforms
  assert.deepEqual(matchingPlatforms(entries, ' PLUGIN_199 '), [entries.at(-1)])
  assert.deepEqual(matchingPlatforms(entries, '频道199'), [entries.at(-1)])
  assert.deepEqual(matchingPlatforms(entries, '不存在'), [])
  assert.deepEqual(matchingPlatforms(entries, ''), entries)
})
