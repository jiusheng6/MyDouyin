package webclient_test

import (
	"encoding/json"
	"testing"
)

// comicJumpHarness reads a 200-page volume in the real static/comic.js and types
// pages to go to, in the strip and then page by page.
const comicJumpHarness = playerDOM + `
const saved = [], shown = []
globalThis.window = new Elem('window')
Elem.prototype.scrollIntoView = function () { if (this.attrs['data-page']) shown.push(Number(this.attrs['data-page'])) }
globalThis.Image = class {}
Object.defineProperty(Elem.prototype, 'options', { get() { return this.children } })
globalThis.fetch = async (path, { body } = {}) => {
  if (path.endsWith('/progress')) saved.push(JSON.parse(body).pageIndex)
  const pages = Array.from({ length: 200 }, (_, index) => ({ index, url: '/media/' + index }))
  return { ok: true, status: 200, headers: { get: () => null }, json: async () => ({ chapterId: 'v1', pageIndex: 41, pages }) }
}
const { openComic } = await import('./comic.js')
const comic = new Elem('main')
await openComic(comic, 'comic', { card: { id: 'a::1' } }, new AbortController().signal)
const box = find(comic, c => c.tag === 'input')
const out = { resumed: [box.value, shown.at(-1)], strip: [], paged: [] }
const type = async value => { box.value = value; box.emit('change'); await settle(900) }
for (const v of ['100', '999', '0', '']) {
  await type(v)
  out.strip.push([Number(box.value), shown.at(-1) + 1, saved.at(-1) + 1])
}
find(comic, c => c.tag === 'button' && c.dataset.mode === 'ltr').emit('click')
for (const v of ['100', '999']) {
  await type(v)
  out.paged.push([Number(box.value), Number(find(comic, c => c.tag === 'img').attrs.alt.match(/\d+/)[0]), saved.at(-1) + 1])
}
console.log(JSON.stringify(out))
process.exit(0)
`

func TestComicJumpsToTypedPage(t *testing.T) {
	raw := runPlayer(t, comicJumpHarness)
	var got struct {
		Resumed      []any
		Strip, Paged [][3]int // the box, the page shown, the page saved
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	if got.Resumed[0] != "42" || got.Resumed[1] != 41. {
		t.Errorf("resumed at %v, want page 42", got.Resumed)
	}
	for i, want := range []int{100, 200, 1, 1} {
		if got.Strip[i] != [3]int{want, want, want} {
			t.Errorf("strip: %v, want page %d", got.Strip[i], want)
		}
	}
	for i, want := range []int{100, 200} {
		if got.Paged[i] != [3]int{want, want, want} {
			t.Errorf("paged: %v, want page %d", got.Paged[i], want)
		}
	}
}
