package dy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

type LiveGift struct {
	ID           int64
	Name         string
	Price        int
	Icon         string `json:"icon,omitempty"`
	Category     string `json:"category,omitempty"`
	OfficialOnly bool   `json:"officialOnly,omitempty"`
	Catalog      bool   `json:"catalog,omitempty"` // regular panel gift, requires fresh account verification
}

type LiveGiftPanel struct {
	Gifts   []LiveGift
	Balance *float64 // Diamonds (including tenths). Nil when the wallet could not be read.
}

// CanSend checks the selection, not the account. SendLiveGift still needs to
// revalidate both the recipient and this exact gift before making a charge.
func (g LiveGift) CanSend() bool {
	const maxSafeInteger = 1<<53 - 1
	if g.OfficialOnly || g.ID <= 0 || g.ID > maxSafeInteger || g.Price <= 0 || int64(g.Price) > maxSafeInteger ||
		g.Name == "" || g.Name != strings.TrimSpace(g.Name) {
		return false
	}
	return (g.Catalog && g.Category == "推荐") || (!g.Catalog && g.Category == "")
}

// Keep the page readiness test and catalog lookup on the same gift bar.
const LiveGiftSelector = `[data-e2e="gifts-container"] :is([class*="gift_item_gift_bar"],[data-e2e="gift-item"])`

// Keep the shortcut bar path separate from the regular catalog path.
// A disabled shortcut must not become available through its catalog entry.
const liveGiftCatalog = `
const gifts = [];
const shortcuts = new Map();
const unavailable = new Set();
const giftNumber = v => typeof v === 'string' && /^(0|[1-9]\d*)$/.test(v) ? Number(v) : v;
for (const el of document.querySelectorAll('` + LiveGiftSelector + `')) {
  let fiber = el[Object.keys(el).find(key => key.startsWith('__reactFiber$'))];
  while (fiber && !fiber.memoizedProps?.gift) fiber = fiber.return;
  const props = fiber?.memoizedProps ?? el[Object.keys(el).find(key => key.startsWith('__reactProps$'))];
  const gift = props?.gift;
  if (!gift) continue;
  const id = giftNumber(gift.id), price = giftNumber(gift.price);
  if (props.isToAnchor !== true || props.disabled || gift.isLocked || gift.isGray ||
      gift.forFansclub || gift.forFirstRecharge || gift.forCustom || gift.sendExtraParams ||
      giftNumber(gift.actionType) || giftNumber(gift.nobleLevel) || giftNumber(gift.vipLevel) ||
      giftNumber(gift.type) !== 1 || giftNumber(gift.lockStatus) !== 0 ||
      giftNumber(gift.fansClubLevel) || giftNumber(gift.honorLevel) || gift.namingAvatar || giftNumber(gift.afterSendAction) ||
      typeof gift.name !== 'string' || !gift.name.trim()) {
    unavailable.add(id);
    continue;
  }
  if (!Number.isSafeInteger(id) || id <= 0) continue;
  if (!Number.isSafeInteger(price) || price <= 0) {
    unavailable.add(id);
    continue;
  }
  // A separately rendered unit can introduce whitespace or a newline. Match
  // whole labels, so e.g. a displayed 11 diamonds never authorizes 1.
  const labels = (el.innerText || '').replace(/(\d)\s*钻/g, '$1钻').split('\n').map(s => s.trim());
  if (!labels.includes(gift.name) || !labels.includes(price + '钻') ||
      labels.some(s => /\d钻/.test(s) && s !== price + '钻')) {
    unavailable.add(id);
    continue;
  }
  if (shortcuts.has(id)) {
    const prior = shortcuts.get(id);
    if (prior.name !== gift.name || prior.price !== price) unavailable.add(id);
    continue;
  }
  const icon = el.querySelector('img')?.currentSrc || gift.image?.urlList?.[0] || gift.image?.url_list?.[0];
  const item = {id, name: gift.name, price, icon: typeof icon === 'string' ? icon : ''};
  shortcuts.set(id, item);
  gifts.push(item);
}
for (const gift of gifts) {
  if (unavailable.has(gift.id)) gift.officialOnly = true;
}
`

type liveGiftReply struct {
	LiveGiftPanel
	Error string
	HTTP  int
	Body  string
}

type roomEval func(context.Context, string) (any, error)

// Only GETs. A failed wallet lookup leaves the balance unknown, and a failed
// room lookup can never authorize a send.
const liveGiftReads = `
const getData = async (path, params, credentials = 'same-origin') => {
  try {
    const url = new URL(path, location.origin);
    url.search = new URLSearchParams({aid:'6383', app_name:'douyin_web', live_id:'1',
      device_platform:'web', language:'zh-CN', ...params});
    const response = await fetch(url, {credentials, cache:'no-store', redirect:'error', signal:AbortSignal.timeout(4000)});
    const result = response.ok && await response.json();
    if (result?.status_code === 0 && result.data) return result.data;
  } catch (_) {}
  return null;
};
const getCatalog = credentials => getData('/webcast/gift/list/',
  {webcast_sdk_version:'2450', room_id:roomID, anchor_id:ownerID}, credentials);
const getBalance = async () => {
  const wallet = await getData('/webcast/wallet/info/', {});
  if (!wallet) return null;
  // Match the web wallet's precedence, but never coerce missing data into a zero.
  const tenths = wallet.diamond_x10 !== undefined;
  const raw = tenths ? wallet.diamond_x10 : wallet.diamond;
  const value = typeof raw === 'string' && /^(0|[1-9]\d*)$/.test(raw) ? Number(raw) : raw;
  return Number.isSafeInteger(value) && value >= 0 ? (tenths ? value / 10 : value) : null;
};
`

// One plain, unlocked, individually priced gift on the recommendation page.
// Bonus, variant, membership and other special flows remain display-only.
const liveGiftPages = `
const singleGifts = new Map();
const ordinarySingle = (page, g, shortcut) => {
  // Shortcut eligibility comes from the visible, signed-in bar. A sparse
  // catalog entry can veto it but cannot authorize a new catalog gift.
  const matches = (v, want) => (shortcut && v === undefined) || giftNumber(v) === want;
  return matches(page.page_type, 1) && page.page_name === '推荐' &&
    matches(g.type, 1) && matches(g.item_type, 1) &&
    [g.is_locked, g.is_gray, g.for_fansclub].every(v => matches(v, false)) &&
    matches(g.gift_preview_info?.lock_status, 0) &&
    !g.gift_preview_info?.client_block_use_scheme_url && !g.scheme_url &&
    !g.gift_preview_info?.block_scheme_url && !g.gift_preview_info?.block_toast &&
    !g.fansclub_info && !g.for_first_recharge && !g.cny_gift &&
    !g.for_custom && !g.for_portal && !g.doodle && !g.naming_avatar && !g.send_extra_params &&
    [g.subs, g.optional_asset_ids, g.gift_buff_infos].every(v => v == null || (Array.isArray(v) && !v.length)) &&
    [g.action_type, g.after_send_action, g.honor_level, g.noble_level, g.vip_level].every(n => matches(n, 0)) &&
    [g.lock_status, g.gift_offline_time, g.fans_club_level, g.biz_type, g.mystery_shop_status, g.selected_dynamic_effect]
      .every(n => n == null || giftNumber(n) === 0);
};
if (catalog) {
    const pages = Array.isArray(catalog.pages) ? catalog.pages : [];
    const categories = new Map();
    for (const page of [...pages, {display:true, page_name:'推荐', gifts:catalog.gifts}]) {
      if (page?.display !== true || !Array.isArray(page.gifts) || typeof page.page_name !== 'string') continue;
      const category = page.page_name.trim();
      if (!category || category.length > 24 || categories.size >= 16) continue;
      const ids = categories.get(category) ?? new Set();
      categories.set(category, ids);
      const entries = [];
      for (const g of page.gifts) {
        if (g?.is_displayed_on_panel !== true || typeof g.name !== 'string' || !g.name.trim()) continue;
        const id = giftNumber(g.id), price = giftNumber(g.diamond_count);
        if (!Number.isSafeInteger(id) || id <= 0) continue;
        if (category === '推荐') {
          const bar = shortcuts.get(id);
          if (bar && (bar.name !== g.name || bar.price !== price || !ordinarySingle(page, g, true))) {
            bar.officialOnly = true;
          }
          // Distinct gifts can have the same name. Reject a conflicting
          // duplicate ID even if the first row passed all checks.
          const prior = singleGifts.get(id);
          if (unavailable.has(id) || bar?.officialOnly || prior === null || !Number.isSafeInteger(price) || price <= 0 ||
              !ordinarySingle(page, g, page.page_type == null) ||
              (prior && (prior.name !== g.name || prior.price !== price))) {
            singleGifts.set(id, null);
          } else if (page.page_type != null) {
            singleGifts.set(id, {id, name:g.name, price});
          }
        }
        if (!Number.isSafeInteger(price) || price <= 0 || ids.has(id)) continue;
        ids.add(id);
        const icon = g.image?.url_list?.[0] || g.icon?.url_list?.[0];
        if (category === '推荐' && shortcuts.has(id)) {
          const bar = shortcuts.get(id);
          if (!bar.icon && typeof icon === 'string') bar.icon = icon;
          continue;
        }
        entries.push({id, name:g.name, price, icon:typeof icon === 'string' ? icon : '', category, officialOnly:true});
        if (gifts.length + entries.length >= 2048) break;
      }
      gifts.push(...entries.sort((a,b) => a.price - b.price));
      if (gifts.length >= 2048) break;
    }
    for (const item of gifts) {
      const candidate = singleGifts.get(item.id);
      if (item.category === '推荐' && candidate?.name === item.name && candidate.price === item.price) {
        item.catalog = true;
        item.officialOnly = false;
      }
    }
}
`

func ReadLiveGifts(ctx context.Context, eval roomEval, room Live) ([]LiveGift, error) {
	panel, err := readLiveGiftPanel(ctx, eval, room, false)
	return panel.Gifts, err
}

// ReadLiveGiftPanel reads the signed-in viewer's catalog and wallet together.
// It never invokes a write, a recharge prompt or a platform gift click.
func ReadLiveGiftPanel(ctx context.Context, eval roomEval, room Live) (LiveGiftPanel, error) {
	return readLiveGiftPanel(ctx, eval, room, true)
}

func readLiveGiftPanel(ctx context.Context, eval roomEval, room Live, account bool) (LiveGiftPanel, error) {
	read := `const catalog = null, balance = null;`
	if account {
		read = `const [catalog, balance] = await Promise.all([roomID && ownerID ? getCatalog() : null, getBalance()]);`
	} else if room.RoomID != "" && room.OwnerID != "" {
		read = `const catalog = await getCatalog('omit'), balance = null;`
	}
	result, err := evalLiveGifts(ctx, eval, room, LiveGift{}, liveGiftReads+read+liveGiftCatalog+liveGiftPages+`
if (!inRoom()) return JSON.stringify({error: '直播间还没准备好，请稍后再试'});
return JSON.stringify({gifts, balance});`)
	if err != nil {
		return LiveGiftPanel{}, err
	}
	if len(result.Gifts) == 0 {
		return result.LiveGiftPanel, errors.New("抖音暂未提供可送礼物")
	}
	for i, g := range result.Gifts {
		result.Gifts[i].Icon = liveGiftIconURL(g.Icon)
	}
	return result.LiveGiftPanel, nil
}

// ErrLiveGiftUnconfirmed means the request may have reached Douyin without a receipt.
var ErrLiveGiftUnconfirmed = errors.New("未收到送礼确认，请核对礼物记录或钻石余额")

// SendLiveGift submits one gift with the price just confirmed by the viewer.
func SendLiveGift(ctx context.Context, eval roomEval, room Live, gift LiveGift) error {
	if room.Ended {
		return errors.New("直播已结束")
	}
	for _, id := range []string{room.WebRID, room.RoomID, room.OwnerID} {
		if n, err := strconv.ParseUint(id, 10, 64); err != nil || n == 0 {
			return errors.New("主播或直播间信息不完整")
		}
	}
	if !gift.CanSend() {
		return errors.New("请选择礼物")
	}
	gift.Icon, gift.Category = "", "" // Display metadata never enters a confirmation.
	result, err := evalLiveGifts(ctx, eval, room, gift, liveGiftReads+`
const [catalog, room, balance] = await Promise.all([
  getCatalog(),
  getData('/webcast/room/web/enter/', {web_rid:webRID, enter_from:'web_live',
    cookie_enabled:navigator.cookieEnabled, screen_width:screen.width, screen_height:screen.height,
    browser_language:navigator.language, browser_platform:navigator.platform, browser_name:'Chrome',
    browser_version:navigator.userAgent?.match(/Chrome\/([\d.]+)/)?.[1] ?? ''}),
  getBalance()
]);
if (!catalog && confirmed.catalog) return JSON.stringify({error:'无法核实当前账号的礼物信息，请刷新后重试'});
const live = room?.data?.[0];
// A broadcaster may restart on the same webRID. Compare decimal strings:
// the actual room and host IDs exceed Number's precision.
if (!inRoom() || (room?.room_status ?? 0) !== 0 || live?.status !== 2 ||
    live.id_str !== roomID || live.owner?.id_str !== ownerID ||
    (live.owner.web_rid && live.owner.web_rid !== webRID)) {
  return JSON.stringify({error:'直播间还没准备好，请稍后再试'});
}
`+liveGiftCatalog+liveGiftPages+`
const current = confirmed.catalog ? singleGifts.get(confirmed.ID) : shortcuts.get(confirmed.ID);
if (!current || current.price !== confirmed.Price || current.name !== confirmed.Name || current.officialOnly) {
  return JSON.stringify({error: '礼物或价格已变化，请刷新后重新选择'});
}
if (balance !== null && current.price > balance) return JSON.stringify({error: '钻石余额不足'});
if (!inRoom() || !window.bdms || typeof window.bdms !== 'object') return JSON.stringify({error: '直播间还没准备好，请稍后再试'});
const url = new URL('/webcast/gift/send/', location.origin);
const source = window.__INVISIBLE_QUERY__ ?? {};
url.search = new URLSearchParams({aid: '6383', app_name: 'douyin_web', live_id: '1', device_platform: 'web',
  language: navigator.language, enter_from: source.enter_from_merge ?? '', cookie_enabled: navigator.cookieEnabled,
  screen_width: screen.width, screen_height: screen.height, browser_language: navigator.language,
  browser_platform: navigator.platform});
const body = new URLSearchParams({room_id: roomID, to_room_id: roomID, to_user_id: ownerID,
  room_anchor_id: ownerID, to_user_ids: '', send_type: '4', send_scene: '1', gift_source: '0', buff_level: '0',
  gift_id: String(current.id), price: String(current.price), count: '1', extra: JSON.stringify({total_count: 1}),
  tags_extra: JSON.stringify({gift_source: confirmed.catalog ? 'gift_panel' : 'gift_bar', enter_from_merge: source.enter_from_merge ?? '', enter_method: source.enter_method ?? '', is_client: false})});
return await new Promise(resolve => {
  const req = new XMLHttpRequest();
  req.open('POST', url.href);
  req.withCredentials = true;
  req.timeout = 8000;
  req.setRequestHeader('Content-Type', 'application/x-www-form-urlencoded');
  req.setRequestHeader('rpc-persist-webcast-trace-id', crypto.randomUUID());
  req.onload = () => resolve(JSON.stringify({http: req.status, body: req.responseText}));
  req.onerror = req.ontimeout = req.onabort = () => resolve('{}');
  req.send(body.toString());
});`)
	if err != nil {
		return err
	}
	var reply struct {
		Code *int `json:"status_code"`
	}
	if result.HTTP != 200 || json.Unmarshal([]byte(result.Body), &reply) != nil || reply.Code == nil {
		return ErrLiveGiftUnconfirmed
	}
	switch *reply.Code {
	case 0:
		return nil
	case 40001:
		return errors.New("钻石余额不足")
	default:
		return fmt.Errorf("抖音未接受送礼（%d）", *reply.Code)
	}
}

func evalLiveGifts(ctx context.Context, eval roomEval, room Live, gift LiveGift, action string) (liveGiftReply, error) {
	args, _ := json.Marshal([]any{room.WebRID, room.RoomID, room.OwnerID, gift})
	// Allow the fresh 4s catalog check and the 8s send to finish separately.
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	value, err := eval(ctx, "const [webRID, roomID, ownerID, confirmed] = "+string(args)+`;
const inRoom = () => location.origin === 'https://live.douyin.com' && location.pathname === '/' + webRID &&
    document.readyState === 'complete';
if (!inRoom()) return JSON.stringify({error: '直播间还没准备好，请稍后再试'});
`+action)
	encoded, _ := value.(string)
	var result liveGiftReply
	if err != nil || json.Unmarshal([]byte(encoded), &result) != nil {
		if gift.ID != 0 {
			return result, ErrLiveGiftUnconfirmed
		}
		return result, errors.New("礼物列表暂时无法读取")
	}
	if result.Error != "" {
		return result, errors.New(result.Error)
	}
	return result, nil
}
