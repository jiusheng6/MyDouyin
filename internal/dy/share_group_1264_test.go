package dy

import (
	"os/exec"
	"strings"
	"testing"
)

// #1264: sharing to a group chat in Douyin's web share panel must match rows
// whose name shares a line with group badges/counts, uses a multi-avatar
// collage or SVG icon, appears under a 群聊 search section with highlighted
// spans and a subtitle, or carries a truncated name with count suffix — while
// refusing to click any partial-prefix or already-sent sibling row.
func TestShareGroupRowMatching1264(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is needed to execute the WebView script")
	}
	t.Setenv("HOME", t.TempDir())
	runner := func(fn string, to Sharee) string {
		w := &fakeWeb{replies: []string{`{"dry":true}`}}
		c := &Client{}
		c.SetWeb(w)
		c.ShareTo(Video{ID: "1"}, to, false)
		m := shareDeadline.FindStringSubmatch(w.scripts[0])
		if m == nil {
			t.Fatal("the share script is not told its deadline")
		}
		return strings.NewReplacer("__RUN__", fn, "__BASE__", m[1], "__SCRIPT__", w.scripts[0]).Replace(shareGroup1264Run)
	}
	js := shareGroup1264DOM +
		runner("runGroup", Sharee{Group: true, ID: "55", Name: "某群聊", Avatar: "https://p3-im-sign.douyinpic.com/tos-cn-i-0813/grp55~tplv-a.jpeg"}) +
		runner("runUnnamed", Sharee{Group: true, ID: "56", Name: "张三、李四、王五、赵六", Avatar: "https://p3-im-sign.douyinpic.com/tos-cn-i-0813/grp56~tplv-a.jpeg"}) +
		runner("runShort", Sharee{Group: true, ID: "57", Name: "测试"}) +
		runner("runEmoji", Sharee{Group: true, ID: "58", Name: "开心[捂脸]群"}) +
		shareGroup1264Cases
	if out, err := exec.CommandContext(t.Context(), node, "-e", js).CombinedOutput(); err != nil {
		t.Fatalf("group share 1264: %v: %s", err, out)
	}
}

const shareGroup1264DOM = `
let now = 0;
const performance = {now: () => now};
const setTimeout = (fn, ms) => { now += ms; fn(); };
class Element {
  constructor(tag, text = '', ...kids) {
    this.tagName = tag.toUpperCase();
    this.text = text;
    this._rect = {width: 100, height: 24, top: 0, left: 0, right: 0};
    this._attrs = {};
    this.replace(...kids);
  }
  replace(...kids) { this._kids = kids; for (const k of kids) k.parentElement = this; return this; }
  rect(r) { this._rect = {...this._rect, ...r}; return this; }
  attr(k, v) { this._attrs[k] = v; this[k] = v; return this; }
  get children() { return this._kids; }
  get textContent() { return this.text + this.children.map(k => k.textContent).join(''); }
  querySelectorAll(sel) { return this.children.flatMap(k => [k, ...k.querySelectorAll('*')]).filter(k => sel === '*' || k.tagName === sel.toUpperCase()); }
  querySelector(sel) { return this.querySelectorAll(sel)[0]; }
  getBoundingClientRect() { return this._rect; }
  contains(e) { return e === this || this.querySelectorAll('*').includes(e); }
  getAttribute(k) { return k in this._attrs ? this._attrs[k] : (this[k] || null); }
  closest(sel) { const k = sel.slice(1, -1); return this.getAttribute(k) ? this : this.parentElement?.closest(sel); }
  dispatchEvent() {}
}
class HTMLInputElement extends Element { set value(v) { this.val = v; } get value() { return this.val || ''; } }
const getComputedStyle = () => ({overflowY:'auto'}), MouseEvent = Event;
const el = (tag, text, ...kids) => new Element(tag, text, ...kids);
`

const shareGroup1264Run = `
async function __RUN__({build, onSearch, extraInputs = []}) {
  now = 0;
  const Date = {now: () => __BASE__ - 45000 + now};
  const window = {}, XMLHttpRequest = class {}, icon = el('span');
  const input = new HTMLInputElement('input');
  input.type = 'text';
  const clicks = [], typed = [];
  const makeBtn = (id, label = '分享', withSvg = false) => {
    const btn = withSvg ? el('button', label, el('svg')) : el('button', label);
    btn.click = () => { clicks.push(id); window.__mdShare = {dry: true}; };
    return btn;
  };
  const list = el('div');
  list.scrollHeight = list.clientHeight = 100;
  list.replace(...build(makeBtn));
  input.dispatchEvent = e => {
    if (e.type !== 'input') return;
    typed.push(input.value);
    if (onSearch) list.replace(...onSearch(input.value, makeBtn));
  };
  const panel = el('div', '', el('span', '分享给朋友'), ...extraInputs, input, list);
  const document = el('div', '', panel);
  document.querySelector = () => icon;
  const result = await (async () => {__SCRIPT__})();
  return {clicks, typed, result};
}
`

const shareGroup1264Cases = `
const want = (label, ok, got) => { if (!ok) throw Error(label + ': ' + JSON.stringify(got)); };
(async () => {
  // 1. Inline group tag + member count on the same line inside a two-line row.
  let got = await runGroup({
    build: btn => [
      el('div', '', el('div', '', el('div', '', el('img')), el('div', '', el('span', '其他好友'))), btn('other')),
      el('div', '',
        el('div', '',
          el('div', '', el('img'), el('img'), el('img'), el('img')), // 4-avatar collage
          el('div', '',
            el('div', '', el('span', '某群聊'), el('span', '群聊'), el('span', '(12)')).rect({top: 0, height: 20}),
            el('div', '12人').rect({top: 22, height: 16}),
          ),
        ),
        btn('group-inline-tag'),
      ),
    ],
  });
  want('inline tag + collage + subtitle', got.clicks.length === 1 && got.clicks[0] === 'group-inline-tag', got);

  // 2. Count suffix variants: （12人）, · 12人, 共12人, 等12人.
  for (const suffix of [' (12)', '（12人）', ' · 12人', ' 共12人', ' [12]', ' 等12人']) {
    got = await runGroup({
      build: btn => [
        el('div', '', el('div', '', el('svg'), el('span', '某群聊' + suffix)), btn('hit')),
      ],
    });
    want('count suffix ' + suffix, got.clicks.length === 1 && got.clicks[0] === 'hit', got);
  }

  // 3. SVG icon (no img) + text node beside inline 群聊 badge + SVG inside button.
  got = await runGroup({
    build: btn => [
      el('div', '',
        el('div', '', el('svg'), el('div', '某群聊', el('span', '群聊'))),
        btn('svg-row', '分享', true),
      ),
    ],
  });
  want('svg icon + text node beside badge + svg button', got.clicks.length === 1 && got.clicks[0] === 'svg-row', got);

  // 4. Badge before name and avatar carrying a 群 badge on the same line.
  got = await runGroup({
    build: btn => [
      el('div', '',
        el('div', '',
          el('div', '', el('img'), el('span', '群')),
          el('div', '', el('span', '群聊'), el('span', '某群聊')),
        ),
        btn('badge-before'),
      ),
    ],
  });
  want('avatar 群 badge + tag before name', got.clicks.length === 1 && got.clicks[0] === 'badge-before', got);

  // 5. Search results under a 群聊 header with highlighted spans and 包含 subtitle,
  // plus a checkbox input before the search box.
  const cb = new HTMLInputElement('input');
  cb.type = 'checkbox';
  got = await runGroup({
    extraInputs: [cb],
    build: btn => [
      el('div', '', el('div', '', el('img'), el('span', '好友甲')), btn('friend-a')),
    ],
    onSearch: (q, btn) => q !== '某群聊' ? [] : [
      el('div', '群聊'),
      el('div', '',
        el('div', '',
          el('div', '', el('img'), el('img')),
          el('div', '',
            el('div', '',
              el('span', '', el('em', '某'), el('span', '群聊')),
              el('span', '(12)'),
              el('span', '群聊'),
            ).rect({top: 0, height: 20}),
            el('div', '', el('span', '包含: '), el('span', '张三')).rect({top: 22, height: 16}),
          ),
        ),
        btn('search-group-hit'),
      ),
    ],
  });
  want('search result under 群聊 header with highlight + checkbox skipped', got.typed[0] === '某群聊' && got.clicks.length === 1 && got.clicks[0] === 'search-group-hit', got);

  // 6. Multi-line innerText inside a single wrapper (e.g. <br> between name and subtitle).
  const multi = el('div', '某群聊包含:张三');
  multi.innerText = '某群聊\n包含: 张三';
  got = await runGroup({
    build: btn => [
      el('div', '', el('div', '', el('svg'), multi), btn('multiline-hit')),
    ],
  });
  want('multiline innerText', got.clicks.length === 1 && got.clicks[0] === 'multiline-hit', got);

  // 7. Unnamed / truncated group name with count suffix and /img/ CDN avatar prefix.
  got = await runUnnamed({
    build: btn => [
      el('div', '',
        el('div', '',
          el('img').attr('src', 'https://p3-pc.douyinpic.com/img/tos-cn-i-0813/grp56~c5_100x100.jpeg'),
          el('span', '张三、李四、王… (5)'),
        ),
        btn('trunc-avatar'),
      ),
    ],
  });
  want('truncated unnamed group with count + /img/ CDN prefix', got.clicks.length === 1 && got.clicks[0] === 'trunc-avatar', got);

  // 8. Truncated unnamed group with full title attribute + inline badge (no avatar).
  got = await runUnnamed({
    build: btn => [
      el('div', '',
        el('div', '',
          el('div', '', el('img'), el('img'), el('img')),
          el('div', '', el('span', '张三、李四…').attr('title', '张三、李四、王五、赵六'), el('span', '群聊')),
        ),
        btn('trunc-title'),
      ),
    ],
  });
  want('truncated unnamed group with title + badge', got.clicks.length === 1 && got.clicks[0] === 'trunc-title', got);

  // 9. Inline Douyin bracket emoji rendered as <img alt="[捂脸]">.
  got = await runEmoji({
    build: btn => [
      el('div', '',
        el('div', '',
          el('span', '', el('span', '开心'), el('img').attr('alt', '[捂脸]'), el('span', '群')),
          el('span', '群聊'),
        ),
        btn('emoji-alt-hit'),
      ),
    ],
  });
  want('inline emoji img alt', got.clicks.length === 1 && got.clicks[0] === 'emoji-alt-hit', got);

  // 10. Safety: refuse partial-prefix wrong groups and highlighted "测试"+"群".
  got = await runGroup({
    build: btn => [
      el('div', '', el('div', '', el('span', '', el('b', '某群聊'), el('span', '2'))), btn('wrong-num')),
      el('div', '', el('div', '', el('span', '某群聊'), el('span', '小分队')), btn('wrong-sub')),
      el('div', '', el('div', '', el('img').attr('src', 'https://p3-pc.douyinpic.com/img/tos-cn-i-0813/other~c5.jpeg'), el('span', '某群… (12)')), btn('wrong-avatar')),
    ],
  });
  want('refuse partial-prefix wrong groups', got.clicks.length === 0 && /未找到可分享的群聊/.test(got.result.reply), got);

  // 11. Safety: target "测试" must NOT match highlighted "测试群" or "群测试".
  got = await runShort({
    build: btn => [
      el('div', '',
        el('div', '', el('span', '', el('span', '测试').rect({left: 0, right: 24}), el('span', '群').rect({left: 24, right: 36}))),
        btn('wrong-highlight-qun'),
      ),
      el('div', '',
        el('div', '', el('span', '', el('span', '群').rect({left: 0, right: 12}), el('span', '测试').rect({left: 12, right: 36}))),
        btn('wrong-highlight-qun-prefix'),
      ),
    ],
  });
  want('refuse highlighted 测试+群 / 群+测试', got.clicks.length === 0 && /未找到可分享的群聊/.test(got.result.reply), got);

  // 12. Safety: already-sent target row must NOT cause a sibling row's 分享 button to be clicked.
  got = await runGroup({
    build: btn => [
      el('div', '', el('div', '', el('span', '某群聊'), el('span', '群聊')), btn('already-sent', '已发送')),
      el('div', '', el('div', '', el('span', '别的好友')), btn('wrong-sibling')),
    ],
  });
  want('already-sent row does not bleed into sibling row', got.clicks.length === 0 && /1 处同名但没对上可分享的行/.test(got.result.reply), got);

  // 13. Priority: unadorned exact match outranks badge-stripped meta match.
  got = await runShort({
    build: btn => [
      el('div', '', el('div', '', el('div', '', el('span', '测试'), el('span', '群聊'))), btn('meta-row')),
      el('div', '', el('div', '', el('span', '测试')), btn('exact-row')),
    ],
  });
  want('exact outranks meta', got.clicks.length === 1 && got.clicks[0] === 'exact-row', got);
})().catch(e => { console.error(e); process.exitCode = 1; });
`
