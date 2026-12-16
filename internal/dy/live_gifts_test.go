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
