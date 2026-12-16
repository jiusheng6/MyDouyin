package dy

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
	"testing"
)

func TestSendLiveGiftChecksReceiptWithoutRetry(t *testing.T) {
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
		out, err := exec.CommandContext(ctx, node, "-e", script).CombinedOutput()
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

func TestReadLiveGiftPagesArePreviewOnly(t *testing.T) {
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
