package app

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"douyin/internal/dy"
	"github.com/egoist/mygo/ui"
)

func TestLiveGiftReadinessRequiresBarOnlyForShortcutPurchase(t *testing.T) {
	for _, tc := range []struct {
		action      livePageAction
		attempt     int
		bar, signed bool
	}{
		{liveReadGiftList, 0, true, false},
		{liveReadGiftList, 20, false, false},
		{livePostGift, 20, true, true},
		{livePostCatalogGift, 0, false, true},
		{livePostCatalogGift, 20, false, true},
		{livePostComment, 20, false, true},
	} {
		check := livePageReadyCheck("123", tc.action, tc.attempt)
		if !strings.Contains(check, "https://live.douyin.com") || !strings.Contains(check, "/123") ||
			!strings.Contains(check, "document.readyState") || strings.Contains(check, "document.querySelector") != tc.bar ||
			strings.Contains(check, "window.bdms") != tc.signed {
			t.Errorf("incorrect page readiness for %+v: %s", tc, check)
		}
	}
}

func TestLiveGiftGridAndChangedPrice(t *testing.T) {
	p := stub("直播", 1)
	room := &dy.Live{WebRID: "123"}
	p.list[0].v.Live, p.list[0].liveEntry = room, livePicked
	chat := &liveRoomView{room: room, signedIn: true, started: time.Now()}
	a := withRoots(&app{pages: []*page{p}, liveChat: chat, signedIn: true, posted: make(chan func(), 1)})
	gifts := []dy.LiveGift{{ID: 1, Name: "玫瑰", Price: 1}, {ID: 2, Name: "灯牌", Price: 5}, {ID: 3, Name: "限定", Price: 0}}
	sent := make(chan bool, 1)
	chat.gifts = liveGiftPanel{open: true, items: gifts, send: func(dy.LiveGift) error { sent <- true; return nil }}
	tt := newTester(a)
	tt.Frame()
	first, ok := tt.Find("玫瑰")
	second, ok2 := tt.Find("灯牌")
	if !ok || !ok2 || first.Y != second.Y || first.X >= second.X || !tt.HasText("5 钻") || !tt.HasText("暂不可送") {
		t.Fatalf("gift grid: %v", tt.Texts())
	}
	click(t, tt, "灯牌 · 5 钻")
	gifts[1].Price = 10
	click(t, tt, "确认送出")
	if chat.gifts.sending || len(sent) > 0 || !tt.HasText("礼物或价格已变化") || !tt.HasText("在抖音官网查看直播间") || len(tt.OpenedURLs()) > 0 {
		t.Fatalf("stale price: %v", tt.Texts())
	}
}

func TestLiveGiftCatalogPagesAndOfficialOnly(t *testing.T) {
	p := stub("直播", 1)
	room := &dy.Live{WebRID: "123"}
	p.list[0].v.Live, p.list[0].liveEntry = room, livePicked
	chat := &liveRoomView{room: room, signedIn: true, started: time.Now()}
	a := withRoots(&app{pages: []*page{p}, liveChat: chat, signedIn: true, posted: make(chan func(), 1)})
	gifts := []dy.LiveGift{{ID: 1, Name: "人气票", Price: 1}}
	for id := 2; id <= 13; id++ {
		gifts = append(gifts, dy.LiveGift{ID: int64(id), Name: fmt.Sprintf("礼物%d", id), Price: id, Category: "推荐", OfficialOnly: true})
	}
	web := dy.LiveGift{ID: 14, Name: "跑车", Price: 1200, Category: "嘉年华", OfficialOnly: true}
	gifts = append(gifts, web)
	chat.gifts = liveGiftPanel{open: true, items: gifts, send: func(dy.LiveGift) error { t.Error("unexpected purchase"); return nil }}
	tt := newTester(a)
	tt.Frame()
	if !tt.HasText("人气票") || !tt.HasText("共 13 件") || tt.HasText("礼物13") {
		t.Fatalf("unexpected first page: %v", tt.Texts())
	}
	click(t, tt, "下一页")
	if !tt.HasText("礼物13") || tt.HasText("人气票") {
		t.Fatalf("next page: %v", tt.Texts())
	}
	click(t, tt, "嘉年华")
	if chat.gifts.page != 0 || !tt.HasText("1200 钻 · 官网") || tt.HasText("礼物13") {
		t.Fatalf("category change: %v", tt.Texts())
	}
	click(t, tt, "跑车 · 1200 钻 · 官网")
	a.confirmLiveGift(chat)
	if len(tt.OpenedURLs()) > 0 || !tt.HasText("仅官网可送") || !tt.HasText("在抖音官网查看直播间") || tt.HasText("确认送出") || chat.gifts.sending || availableGift(gifts, web) {
		t.Fatalf("preview must not open a browser or trigger confirmation: %v", tt.Texts())
	}
	click(t, tt, "返回列表")
	if chat.gifts.selected.ID != 0 || !tt.HasText("1200 钻 · 官网") {
		t.Fatalf("return to catalog: %v", tt.Texts())
	}
	web.OfficialOnly = false
	if availableGift(gifts, web) {
		t.Fatal("a changed selection cannot promote a preview to a direct gift")
	}
}

func TestLiveGiftCatalogEligibility(t *testing.T) {
	gift := dy.LiveGift{ID: 7, Name: "玫瑰", Price: 1, Category: "推荐", Catalog: true}
	bar := dy.LiveGift{ID: gift.ID, Name: gift.Name, Price: 1}
	restricted := dy.LiveGift{ID: gift.ID, Name: gift.Name, Price: 1, Category: "粉丝团", OfficialOnly: true}
	if !availableGift([]dy.LiveGift{restricted, gift}, gift) || !availableGift([]dy.LiveGift{restricted, bar}, bar) {
		t.Fatal("a read-only copy in another category masked a valid gift")
	}
	if availableGift([]dy.LiveGift{bar}, gift) || availableGift([]dy.LiveGift{gift}, bar) {
		t.Fatal("shortcut and catalog cannot authorize one another")
	}
	for _, change := range []func(*dy.LiveGift){
		func(g *dy.LiveGift) { g.Category = "粉丝团" },
		func(g *dy.LiveGift) { g.Category = "" },
		func(g *dy.LiveGift) { g.Catalog = false },
		func(g *dy.LiveGift) { g.Price = 0 },
		func(g *dy.LiveGift) { g.OfficialOnly = true },
	} {
		bad := gift
		change(&bad)
		if availableGift([]dy.LiveGift{bad}, bad) || availableGift([]dy.LiveGift{bad}, gift) {
			t.Fatalf("invalid catalog entry allowed: %+v", bad)
		}
	}
	higher := gift
	higher.Price = 5
	if !availableGift([]dy.LiveGift{higher}, higher) || availableGift([]dy.LiveGift{higher}, gift) {
		t.Fatal("ordinary catalog gifts must still match the exact selected price")
	}
	renamed := gift
	renamed.Name = "其他礼物"
	if availableGift([]dy.LiveGift{renamed}, gift) || availableGift([]dy.LiveGift{gift, renamed}, gift) {
		t.Fatal("a renamed or ambiguous entry was accepted")
	}
}

func TestLiveGiftCatalogConfirmationAndRetry(t *testing.T) {
	p := stub("直播", 1)
	room := &dy.Live{WebRID: "123"}
	p.list[0].v.Live, p.list[0].liveEntry = room, livePicked
	chat := &liveRoomView{room: room, signedIn: true, started: time.Now()}
	a := withRoots(&app{pages: []*page{p}, liveChat: chat, signedIn: true, posted: make(chan func(), 2)})
	gift := dy.LiveGift{ID: 7, Name: "玫瑰", Price: 1, Category: "推荐", Catalog: true}
	restricted := dy.LiveGift{ID: 7, Name: "玫瑰", Price: 1, Category: "粉丝团", OfficialOnly: true}
	items := []dy.LiveGift{restricted, gift}
	sent := make(chan dy.LiveGift, 3)
	const failed = "无法核实当前账号的礼物信息，请刷新后重试"
	chat.gifts = liveGiftPanel{
		open: true, items: items,
		load: func() (dy.LiveGiftPanel, error) { return dy.LiveGiftPanel{Gifts: items}, nil },
		send: func(g dy.LiveGift) error {
			sent <- g
			if len(sent) == 1 {
				return errors.New(failed)
			}
			return nil
		},
	}
	tt := newTester(a)
	update := func() {
		t.Helper()
		select {
		case f := <-a.posted:
			f()
			tt.Frame()
		case <-time.After(time.Second):
			t.Fatal("missing mock operation")
		}
	}
	tt.Frame()
	click(t, tt, "玫瑰 · 1 钻 · 官网")
	a.confirmLiveGift(chat)
	if chat.gifts.sending || tt.HasText("确认送出") || !tt.HasText("仅官网可送") {
		t.Fatal("read-only copy offered a charge")
	}
	click(t, tt, "返回列表")
	click(t, tt, "推荐")
	click(t, tt, "玫瑰 · 1 钻")
	if chat.gifts.sending || !tt.HasText("扣除 1 钻") || !tt.HasText("确认送出") || len(sent) != 0 {
		t.Fatalf("expected one-diamond confirmation: %v", tt.Texts())
	}
	click(t, tt, "取消")
	a.confirmLiveGift(chat)
	if chat.gifts.sending || len(sent) != 0 {
		t.Fatal("canceled selection was submitted")
	}
	click(t, tt, "玫瑰 · 1 钻")
	click(t, tt, "确认送出")
	a.confirmLiveGift(chat)
	update()
	if len(sent) != 1 || !tt.HasText(failed) || tt.HasText("确认送出") || len(chat.gifts.items) != 0 {
		t.Fatalf("preflight failure should require refresh: %v", tt.Texts())
	}
	click(t, tt, "刷新礼物")
	update()
	click(t, tt, "推荐")
	click(t, tt, "玫瑰 · 1 钻")
	if len(sent) != 1 || chat.gifts.sending {
		t.Fatal("retry was submitted without a second confirmation")
	}
	click(t, tt, "确认送出")
	a.confirmLiveGift(chat)
	update()
	a.confirmLiveGift(chat)
	update() // read the fresh catalog and wallet, with no extra send
	if len(sent) != 2 || <-sent != gift || <-sent != gift || !tt.HasText("已送出 玫瑰 ×1") || chat.gifts.sending || len(tt.OpenedURLs()) != 0 {
		t.Fatalf("expected one submission per confirmation: %v", tt.Texts())
	}
}

func TestLiveGiftRequiresNativeConfirmation(t *testing.T) {
	t.Parallel()
	p := stub("直播", 1)
	p.list[0].v.Author = "主播甲"
	room := &dy.Live{WebRID: "123"}
	p.list[0].v.Live, p.list[0].liveEntry = room, livePicked
	gift := dy.LiveGift{ID: 463, Name: "小心心", Price: 1}
	chat := &liveRoomView{room: room, signedIn: true, started: time.Now()}
	a := withRoots(&app{pages: []*page{p}, liveChat: chat, signedIn: true, posted: make(chan func(), 1)})
	sent := make(chan dy.LiveGift, 2)
	chat.gifts.load = func() (dy.LiveGiftPanel, error) { return dy.LiveGiftPanel{Gifts: []dy.LiveGift{gift}}, nil }
	chat.gifts.send = func(g dy.LiveGift) error { sent <- g; return dy.ErrLiveGiftUnconfirmed }
	tt := newTester(a)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	update := func() {
		t.Helper()
		select {
		case f := <-a.posted:
			f()
			tt.Frame()
		case <-time.After(time.Second):
			t.Fatal("gift operation did not complete")
		}
	}
	click("送礼")
	update()
	click("小心心 · 1 钻")
	if len(tt.OpenedURLs()) != 0 || len(sent) != 0 || !tt.HasText("送礼给 主播甲") || !tt.HasText("扣除 1 钻") || !tt.HasText("余额未知") {
		t.Fatalf("gift selection must only display confirmation: %v", tt.Texts())
	}
	click("取消")
	click("小心心 · 1 钻")
	click("确认送出")
	a.confirmLiveGift(chat)
	update()
	if len(sent) != 1 || <-sent != gift || !tt.HasText("未收到送礼确认") || tt.HasText("确认送出") {
		t.Fatalf("uncertain purchase must stay blocked: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	click("送礼")
	if !tt.HasText("未收到送礼确认") || tt.HasText("确认送出") {
		t.Fatal("reopening the dialog removed the unconfirmed purchase warning")
	}
	chat.gifts.load = func() (dy.LiveGiftPanel, error) {
		balance := 2.5
		return dy.LiveGiftPanel{Gifts: []dy.LiveGift{gift}, Balance: &balance}, nil
	}
	click("刷新余额")
	update()
	a.confirmLiveGift(chat)
	if !tt.HasText("未收到送礼确认") || !tt.HasText("余额 2.5 钻") || len(chat.gifts.items) != 0 || len(sent) != 0 {
		t.Fatalf("a balance read must not resolve an uncertain gift: %v", tt.Texts())
	}
}

func TestLiveGiftPanelBalanceAndReceipt(t *testing.T) {
	p := stub("直播", 1)
	room := &dy.Live{WebRID: "123"}
	p.list[0].v.Live, p.list[0].v.Author, p.list[0].liveEntry = room, "主播乙", livePicked
	chat := &liveRoomView{room: room, signedIn: true, started: time.Now()}
	a := withRoots(&app{pages: []*page{p}, liveChat: chat, signedIn: true, posted: make(chan func(), 2)})
	gift := dy.LiveGift{ID: 9, Name: "鲜花", Price: 5, Category: "推荐", Catalog: true}
	sent := make(chan dy.LiveGift, 2)
	chat.gifts.send = func(g dy.LiveGift) error { sent <- g; return nil }
	balances := []float64{0, 4.9, 5, 1.3}
	chat.gifts.load = func() (dy.LiveGiftPanel, error) {
		if len(balances) == 0 {
			return dy.LiveGiftPanel{}, errors.New("礼物列表暂时无法读取")
		}
		balance := balances[0]
		balances = balances[1:]
		return dy.LiveGiftPanel{Gifts: []dy.LiveGift{gift}, Balance: &balance}, nil
	}
	tt := newTester(a)
	update := func() {
		t.Helper()
		select {
		case f := <-a.posted:
			f()
			tt.Frame()
		case <-time.After(time.Second):
			t.Fatal("mock gift operation missing")
		}
	}
	click(t, tt, "送礼")
	for _, want := range []string{"余额 0 钻", "余额 4.9 钻"} {
		update()
		if !tt.HasText(want) || tt.HasText("余额未知") || tt.HasText("确认送出") {
			t.Fatalf("wrong list after refresh: %v", tt.Texts())
		}
		click(t, tt, "鲜花 · 5 钻")
		a.confirmLiveGift(chat)
		if !tt.HasText(want) || !tt.HasText("钻石余额不足") || chat.gifts.sending || len(sent) != 0 {
			t.Fatalf("insufficient wallet allowed a charge: %v", tt.Texts())
		}
		click(t, tt, "刷新余额和礼物")
	}
	update()
	click(t, tt, "鲜花 · 5 钻")
	if len(sent) != 0 || !tt.HasText("送礼给 主播乙") || !tt.HasText("鲜花 ×1") || !tt.HasText("合计扣除 5 钻") ||
		!tt.HasText("余额 5 钻") || tt.HasText("钻石余额不足") {
		t.Fatalf("confirmation details: %v", tt.Texts())
	}
	click(t, tt, "确认送出")
	a.confirmLiveGift(chat)
	update()
	if !tt.HasText("已送出 鲜花 ×1") || tt.HasText("余额 5 钻") || !chat.gifts.loading {
		t.Fatalf("receipt should discard the old balance: %v", tt.Texts())
	}
	update()
	if !tt.HasText("余额 1.3 钻") || !tt.HasText("已送出 鲜花 ×1") || len(sent) != 1 || <-sent != gift {
		t.Fatalf("must use the returned balance instead of subtracting the price: %v", tt.Texts())
	}
	click(t, tt, "刷新余额和礼物")
	update()
	if !tt.HasText("余额未知") || tt.HasText("余额 1.3 钻") || !tt.HasText("已送出 鲜花 ×1") || len(sent) != 0 {
		t.Fatalf("failed read must neither erase a receipt nor assume a balance: %v", tt.Texts())
	}
}
