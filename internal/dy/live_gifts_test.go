package dy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"testing"
)

func TestSendLiveGiftChecksReceiptWithoutRetry(t *testing.T) {
	t.Parallel()
	room := Live{WebRID: "123", RoomID: "7700000000000000001", OwnerID: "7700000000000000002"}
	gift := LiveGift{ID: 463, Name: "小心心", Price: 1, Icon: "https://cdn.douyinpic.com/demo.png"}
	for _, tc := range []struct {
		reply liveGiftReply
		want  string
	}{
		{liveGiftReply{HTTP: 200, Body: `{"status_code":0}`}, ""},
		{liveGiftReply{HTTP: 200, Body: `{"status_code":40001}`}, "钻石余额不足"},
		{liveGiftReply{Error: "礼物或价格已变化，请刷新后重新选择"}, "礼物或价格已变化"},
		{liveGiftReply{HTTP: 200, Body: `{"data":{"status_code":0}}`}, ErrLiveGiftUnconfirmed.Error()},
	} {
		calls := 0
		err := SendLiveGift(t.Context(), func(_ context.Context, code string) (any, error) {
			calls++
			if !strings.Contains(code, `["123","7700000000000000001","7700000000000000002",{"ID":463,"Name":"小心心","Price":1}]`) || !strings.Contains(code, "current.price !== confirmed.Price") {
				t.Fatal("missing confirmed gift or room guard")
			}
			out, err := json.Marshal(tc.reply)
			return string(out), err
		}, room, gift)
		if calls != 1 || (tc.want == "" && err != nil) || (tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want))) {
			t.Fatalf("got %d requests and %v, want 1 request and %q", calls, err, tc.want)
		}
	}
	err := SendLiveGift(t.Context(), func(context.Context, string) (any, error) { return nil, context.DeadlineExceeded }, room, gift)
	if !errors.Is(err, ErrLiveGiftUnconfirmed) {
		t.Fatalf("missing uncertain result, got %v", err)
	}
}

func TestReadLiveGiftsChecksBarAndPrice(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node for the isolated gift bar")
	}
	gifts, err := ReadLiveGifts(t.Context(), func(ctx context.Context, code string) (any, error) {
		script := `
const location = {origin:'https://live.douyin.com', pathname:'/123'};
function item(id, overrides={}, label='1 钻', anchor=true) {
  const gift = {id, name:'示例', price:'1', type:'1', lockStatus:'0', ...overrides};
  const props = {gift, isToAnchor: anchor};
  const node = {innerText:'示例\n'+label, querySelector:()=>null};
  if (id === '1') node.__reactFiber$x = {return:{memoizedProps:props}};
  else node.__reactProps$x = props;
  return node;
}
const document = {readyState:'complete', querySelectorAll:()=>[
  item('1', {image:{urlList:['https://img.douyinpic.com/x']}}),
  item(1), item(2, {image:{url_list:['https://example.org/x']}}, '1\n钻'),
  item(3, {}, '11钻'), item(4, {lockStatus:1}), item(5, {fansClubLevel:'2'}),
  item(6, {type:2}), item(7, {}, '1钻', false), item(8, {lockStatus:null}),
  item(9, {price:1.5}), item(10, {price:0}), item('9007199254740993')
]};
console.log((function(){` + code + `})());`
		cmd := exec.CommandContext(ctx, node, "-")
		cmd.Stdin = strings.NewReader(script)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("gift bar: %v %s", err, out)
		}
		return string(out), nil
	}, Live{WebRID: "123"})
	if err != nil || len(gifts) != 2 || gifts[0].ID != 1 || gifts[0].Price != 1 ||
		gifts[0].Icon != "https://img.douyinpic.com/x" || gifts[1].ID != 2 || gifts[1].Icon != "" {
		t.Fatalf("unexpected catalog %+v: %v", gifts, err)
	}
}

func TestReadLiveGiftPagesMissingEligibilityArePreviewOnly(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node for the isolated catalog")
	}
	room := Live{WebRID: "123", RoomID: "777", OwnerID: "888"}
	read := func(reply string) []LiveGift {
		t.Helper()
		gifts, err := ReadLiveGifts(t.Context(), func(ctx context.Context, code string) (any, error) {
			script := `
const location = {origin:'https://live.douyin.com', pathname:'/123'};
const document = {readyState:'complete', querySelectorAll:()=>[{
  __reactProps$x:{isToAnchor:true, gift:{id:1,name:'人气票',price:1,type:1,lockStatus:0}},
  innerText:'人气票\n1 钻', querySelector:()=>null
}]};
let calls = 0;
const fetch = async (url, opts) => {
  if (url.origin !== location.origin || url.pathname !== '/webcast/gift/list/' ||
    url.searchParams.get('room_id') !== '777' || url.searchParams.get('anchor_id') !== '888' ||
    opts.credentials !== 'omit' || opts.redirect !== 'error' || opts.method || opts.body) process.exit(1);
  calls++;
  return {ok:true,json:async()=>{` + reply + `}};
};
(async()=>{` + code + `})().then(result=>{ if (calls !== 1) process.exit(1); console.log(result) });`
			cmd := exec.CommandContext(ctx, node, "-")
			cmd.Stdin = strings.NewReader(script)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("gift catalog: %v %s", err, out)
			}
			return string(out), nil
		}, room)
		if err != nil {
			t.Fatal(err)
		}
		return gifts
	}
	gifts := read(`
const item = (id,name,diamond_count,extra={}) => ({id,name,diamond_count,is_displayed_on_panel:true,...extra});
return {status_code:0,data:{gifts:[],pages:[
  {page_name:'推荐',display:true,gifts:[
    item(1,'人气票',1), item(2,'跑车',1200,{type:13}), item('3','玫瑰','1',{image:{url_list:['https://example.org/x']}}),
    item(3,'玫瑰',1), item(4,'隐藏',1,{is_displayed_on_panel:false}), item(5,'红包',0), item(6,'未知',1.5)]},
  {page_name:'隐藏分类',display:false,gifts:[item(7,'隐藏',1)]},
  {page_name:'粉丝团',display:true,gifts:[item(8,'灯牌',1,{icon:{url_list:['https://cdn.douyinpic.com/x']}})]}
]}};`)
	if len(gifts) != 4 || gifts[0].OfficialOnly || !gifts[1].OfficialOnly || gifts[1].Name != "玫瑰" || gifts[1].Icon != "" ||
		gifts[2].Name != "跑车" || gifts[2].Price != 1200 || !gifts[2].OfficialOnly ||
		gifts[3].Category != "粉丝团" || !gifts[3].OfficialOnly || gifts[3].Icon != "https://cdn.douyinpic.com/x" {
		t.Fatalf("unexpected gift pages %+v", gifts)
	}
	if err := SendLiveGift(t.Context(), func(context.Context, string) (any, error) {
		t.Fatal("a preview gift must not reach the page")
		return nil, nil
	}, room, gifts[1]); err == nil {
		t.Fatal("catalog price must not authorize a purchase")
	}
	if changed := read(`return {status_code:0,data:{gifts:[{id:1,name:'人气票',diamond_count:9,is_displayed_on_panel:true}]}};`); len(changed) != 1 || !changed[0].OfficialOnly {
		t.Fatalf("price mismatch must disable direct gifting: %+v", changed)
	}
	if fallback := read(`throw Error('timeout');`); len(fallback) != 1 || fallback[0].OfficialOnly || fallback[0].ID != 1 {
		t.Fatalf("catalog failure should preserve the validated shortcut bar: %+v", fallback)
	}
}

func TestLiveGiftCatalogAccountCheck(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node for the isolated catalog and payment checks")
	}
	room := Live{WebRID: "123", RoomID: "7700000000000000001", OwnerID: "7700000000000000002"}
	// Execute the exact generated script. No browser, account or network.
	// Check the calls outside its try/catch so it cannot swallow an assertion.
	mock := func(t *testing.T, credentials, setup string, posts int) roomEval {
		calls := 0
		return func(ctx context.Context, code string) (any, error) {
			calls++
			if calls != 1 {
				t.Fatal("unexpected retry of the page script")
			}
			script := fmt.Sprintf(`
const assert = require('node:assert/strict');
const location = {origin:'https://live.douyin.com', pathname:'/123'};
const window = {bdms:{}}, navigator = {language:'zh-CN', cookieEnabled:true, platform:'mock'};
const screen = {width:1280, height:720}, crypto = {randomUUID:()=>'mock-trace'};
const bar = [], document = {readyState:'complete',querySelectorAll:()=>bar};
const item = {id:'463',name:'小心心',diamond_count:'1',is_displayed_on_panel:true,
  type:1,item_type:1,is_locked:false,is_gray:false,gift_preview_info:{lock_status:0},
  for_fansclub:false,action_type:0,after_send_action:0,honor_level:0,noble_level:0,vip_level:0};
const page = {page_name:'推荐',page_type:1,display:true,gifts:[item]};
const reply = {status_code:0,data:{pages:[page]}};
const activeRoom = {status:2,id_str:'7700000000000000001',owner:{id_str:'7700000000000000002',web_rid:'123'}};
const roomReply = {status_code:0,data:{room_status:0,data:[activeRoom]}};
const wallet = {status_code:0,data:{diamond_x10:600}};
let timeout = false, switched = false, offline = false, walletUnavailable = false;
let panelOnly = false, expectedPrice = '1', expectedSource = 'gift_panel';
%s
const reads = [], sent = [];
globalThis.fetch = window.fetch = async (url, options) => {
  reads.push([new URL(url),options]);
  if (offline) throw Error('mock preflight failed');
  if (switched) location.pathname = '/999';
  if (url.pathname === '/webcast/room/web/enter/') return {ok:true,json:async()=>roomReply};
  if (url.pathname === '/webcast/wallet/info/') {
    if (walletUnavailable) throw Error('wallet unavailable');
    return {ok:true,json:async()=>wallet};
  }
  return {ok:true,json:async()=>reply};
};
globalThis.XMLHttpRequest = window.XMLHttpRequest = class {
  open(method,url) { this.method = method; this.url = new URL(url); }
  setRequestHeader() {}
  send(body) {
    sent.push([this,new URLSearchParams(body)]);
    if (timeout) return this.ontimeout();
    this.status = 200;
    this.responseText = '{"status_code":0}';
    this.onload();
  }
};
(async()=>{%s})().then(result=>{
  const credentials = %q;
  const paths = ['/webcast/gift/list/'];
  if (credentials === 'same-origin') {
    paths.push('/webcast/wallet/info/');
    if (!panelOnly) paths.push('/webcast/room/web/enter/');
  }
  assert.deepEqual(reads.map(([url])=>url.pathname).sort(), paths.sort());
  for (const [url,opts] of reads) {
    assert.equal(url.origin,location.origin);
    if (url.pathname === '/webcast/gift/list/') {
      assert.equal(url.searchParams.get('room_id'),'7700000000000000001');
      assert.equal(url.searchParams.get('anchor_id'),'7700000000000000002');
    }
    if (url.pathname === '/webcast/room/web/enter/') assert.equal(url.searchParams.get('web_rid'),'123');
    assert.equal(opts.method || 'GET','GET');
    assert.equal(opts.body,undefined);
    assert.equal(opts.credentials,credentials);
    assert.equal(opts.redirect,'error');
    assert.equal(opts.cache,'no-store');
  }
  assert.equal(sent.length,%d);
  for (const [request,form] of sent) {
    assert.equal(request.method,'POST');
    assert.equal(request.url.origin,location.origin);
    assert.equal(request.url.pathname,'/webcast/gift/send/');
    assert.equal(request.withCredentials,true);
    assert.ok(request.timeout > 0);
    for (const key of ['room_id','to_room_id']) assert.deepEqual(form.getAll(key),['7700000000000000001']);
    for (const key of ['room_anchor_id','to_user_id']) assert.deepEqual(form.getAll(key),['7700000000000000002']);
    assert.deepEqual(form.getAll('gift_id'),['463']);
    assert.deepEqual(form.getAll('price'),[expectedPrice]);
    assert.deepEqual(form.getAll('count'),['1']);
    assert.equal(JSON.parse(form.get('extra')).total_count,1);
    assert.equal(JSON.parse(form.get('tags_extra')).gift_source,expectedSource);
  }
  console.log(result);
}).catch(error=>{ console.error(error); process.exitCode = 1; });`, setup, code, credentials, posts)
			cmd := exec.CommandContext(ctx, node, "-")
			cmd.Stdin = strings.NewReader(script)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("catalog script failed: %v %s", err, out)
			}
			return string(out), nil
		}
	}
	gifts, err := ReadLiveGifts(t.Context(), mock(t, "omit", `
page.gifts.push({...item,id:464,is_locked:true}, {...item,id:465,for_fansclub:true},
  {...item,id:466,diamond_count:2}, {...item,id:467}, {...item,id:467,name:'冲突'});`, 0), room)
	gift := LiveGift{ID: 463, Name: "小心心", Price: 1, Category: "推荐", Catalog: true}
	if err != nil || len(gifts) != 5 || gifts[0] != gift {
		t.Fatalf("ordinary one-diamond gift missing: %+v (%v)", gifts, err)
	}
	for _, g := range gifts[1:] {
		if g.ID == 466 {
			if !g.CanSend() || g.Price != 2 || !g.Catalog {
				t.Fatalf("ordinary gift missing: %+v", g)
			}
			continue
		}
		if !g.OfficialOnly || g.Catalog {
			t.Fatalf("restricted gift must be preview-only: %+v", g)
		}
	}
	for _, tc := range []struct {
		name, setup string
		want        float64 // negative denotes unknown
	}{
		{"tenths take precedence", "wallet.data = {diamond_x10:'527',diamond:52}", 52.7},
		{"zero", "wallet.data = {diamond_x10:0,diamond:10}", 0},
		{"legacy", "wallet.data = {diamond:'16'}", 16},
		{"not signed in", "wallet.status_code = 403", -1},
		{"missing", "wallet.data = {}", -1},
		{"malformed", "wallet.data = {diamond_x10:null,diamond:90}", -1},
		{"not a number", "wallet.data = {diamond:'1万'}", -1},
		{"wallet offline", "walletUnavailable = true", -1},
	} {
		t.Run("balance/"+tc.name, func(t *testing.T) {
			panel, err := ReadLiveGiftPanel(t.Context(), mock(t, "same-origin", "panelOnly = true; "+tc.setup, 0), room)
			if err != nil || len(panel.Gifts) != 1 || panel.Gifts[0] != gift {
				t.Fatalf("unexpected list %+v: %v", panel.Gifts, err)
			}
			if tc.want < 0 && panel.Balance != nil || tc.want >= 0 && (panel.Balance == nil || *panel.Balance != tc.want) {
				t.Fatalf("balance %v, want %v", panel.Balance, tc.want)
			}
		})
	}
	t.Run("52 diamonds one gift", func(t *testing.T) {
		regular := gift
		regular.Price = 52
		err := SendLiveGift(t.Context(), mock(t, "same-origin", "expectedPrice = item.diamond_count = '52'", 1), room, regular)
		if err != nil {
			t.Fatal(err)
		}
	})
	t.Run("bar also rechecks account eligibility", func(t *testing.T) {
		shortcut := LiveGift{ID: 463, Name: "小心心", Price: 1}
		const setup = `
expectedSource='gift_bar';
bar.push({__reactProps$x:{isToAnchor:true,gift:{id:463,name:'小心心',price:1,type:1,lockStatus:0}},
  innerText:'小心心\n1 钻', querySelector:()=>null});`
		for _, change := range []string{"", "page.gifts=[]", "delete item.gift_preview_info"} {
			if err := SendLiveGift(t.Context(), mock(t, "same-origin", setup+change, 1), room, shortcut); err != nil {
				t.Fatalf("valid shortcut %s: %v", change, err)
			}
		}
		for _, change := range []string{
			"item.is_gray=true", "item.diamond_count=9", "page.gifts.push({...item,name:'另一件礼物'})",
			"bar[0].innerText='小心心\\n1 钻\\n9 钻'", "bar[0].__reactProps$x.disabled=true",
			"activeRoom.owner.id_str='7700000000000000003'", "bar.length=0",
		} {
			if err := SendLiveGift(t.Context(), mock(t, "same-origin", setup+change, 0), room, shortcut); err == nil {
				t.Fatalf("stale or unavailable shortcut accepted: %s", change)
			}
		}
		panel, err := ReadLiveGiftPanel(t.Context(), mock(t, "same-origin", setup+"panelOnly=true;item.is_locked=true", 0), room)
		if err != nil || len(panel.Gifts) != 1 || panel.Gifts[0].CanSend() {
			t.Fatalf("locked shortcut presented as available: %+v, %v", panel.Gifts, err)
		}
	})
	for _, tc := range []struct {
		name, setup string
		posts       int
		want        string
	}{
		{"send once", "", 1, ""},
		{"low balance", "wallet.data.diamond_x10 = 9", 0, "钻石余额不足"},
		{"room reopened", "activeRoom.id_str = '7700000000000000003'", 0, "直播间还没准备好"},
		{"room ended", "activeRoom.status = 4", 0, "直播间还没准备好"},
		{"room hidden", "roomReply.status_code = 400", 0, "直播间还没准备好"},
		{"owner changed", "activeRoom.owner.id_str = '7700000000000000001'", 0, "直播间还没准备好"},
		{"rounding unsafe", "activeRoom.owner.id_str = 7700000000000000002", 0, "直播间还没准备好"},
		{"special effect", "item.type = 2", 0, "礼物或价格已变化"},
		{"variant", "item.optional_asset_ids = [1]", 0, "礼物或价格已变化"},
		{"gray", "item.is_gray = true", 0, "礼物或价格已变化"},
		{"price conflict", "page.gifts.push({...item,diamond_count:2})", 0, "礼物或价格已变化"},
		{"restricted duplicate", "reply.data.gifts=[{...item,is_locked:true}]", 0, "礼物或价格已变化"},
		{"timeout", "timeout = true", 1, ErrLiveGiftUnconfirmed.Error()},
		{"locked", "item.is_locked = true", 0, "礼物或价格已变化"},
		{"locked status", "item.lock_status = 2", 0, "礼物或价格已变化"},
		{"locked preview", "item.gift_preview_info.lock_status = 1", 0, "礼物或价格已变化"},
		{"missing environment", "window.bdms = null", 0, "直播间还没准备好"},
		{"fans only", "item.for_fansclub = true", 0, "礼物或价格已变化"},
		{"price changed", "item.diamond_count = 2", 0, "礼物或价格已变化"},
		{"same id conflict", "page.gifts.push({...item, name:'冲突'})", 0, "礼物或价格已变化"},
		{"renamed", "item.name = '已改名'", 0, "礼物或价格已变化"},
		{"different id", "item.id = 111", 0, "礼物或价格已变化"},
		{"different category", "page.page_name = '粉丝团'", 0, "礼物或价格已变化"},
		{"restricted shortcut", "bar.push({__reactProps$x:{gift:{id:463,lockStatus:1},isToAnchor:true}})", 0, "礼物或价格已变化"},
		{"room changed during preflight", "switched = true", 0, "直播间还没准备好"},
		{"preflight failed", "offline = true", 0, "无法核实当前账号"},
		{"preflight denied", "reply.status_code = 403", 0, "无法核实当前账号"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := SendLiveGift(t.Context(), mock(t, "same-origin", tc.setup, tc.posts), room, gift)
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

func TestLiveGiftCatalogRejectsInvalidSelectionBeforeEval(t *testing.T) {
	room := Live{WebRID: "123", RoomID: "777", OwnerID: "888"}
	never := func(context.Context, string) (any, error) {
		t.Fatal("invalid selection reached the page")
		return nil, nil
	}
	for _, gift := range []LiveGift{
		{ID: 463, Name: "小心心", Category: "推荐", Price: 1},
		{ID: 463, Name: "小心心", Catalog: true, Category: "推荐", Price: 0},
		{ID: 9007199254740993, Name: "小心心", Catalog: true, Category: "推荐", Price: 2},
		{ID: 463, Name: "小心心", Catalog: true, Category: "粉丝团", Price: 1},
		{ID: 463, Name: "小心心", Catalog: true, Category: "推荐", Price: 1, OfficialOnly: true},
	} {
		if err := SendLiveGift(t.Context(), never, room, gift); err == nil {
			t.Fatalf("invalid selection accepted: %+v", gift)
		}
	}
}
