package dy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"
)

type LiveGift struct {
	ID           int64
	Name         string
	Price        int
	Icon         string `json:"icon,omitempty"`
	Category     string `json:"category,omitempty"`
	OfficialOnly bool   `json:"officialOnly,omitempty"`
	Catalog      bool   `json:"catalog,omitempty"` // one-diamond candidate, requires fresh account verification
}

// Keep the page readiness test and catalog lookup on the same gift bar.
const LiveGiftSelector = `[data-e2e="gifts-container"] :is([class*="gift_item_gift_bar"],[data-e2e="gift-item"])`

// Keep the shortcut bar path separate from the one-diamond catalog path.
// A disabled shortcut must not become available through its catalog entry.
const liveGiftCatalog = `
const gifts = [];
const seen = new Set();
const unavailable = new Set();
const giftNumber = v => typeof v === 'string' && /^(0|[1-9]\d*)$/.test(v) ? Number(v) : v;
for (const el of document.querySelectorAll('` + LiveGiftSelector + `')) {
  let fiber = el[Object.keys(el).find(key => key.startsWith('__reactFiber$'))];
  while (fiber && !fiber.memoizedProps?.gift) fiber = fiber.return;
  const props = fiber?.memoizedProps ?? el[Object.keys(el).find(key => key.startsWith('__reactProps$'))];
  const gift = props?.gift;
  if (!gift) continue;
  const id = giftNumber(gift.id), price = giftNumber(gift.price);
  if (props.isToAnchor !== true || giftNumber(gift.type) !== 1 || giftNumber(gift.lockStatus) !== 0 ||
      giftNumber(gift.fansClubLevel) || giftNumber(gift.honorLevel) || gift.namingAvatar || gift.afterSendAction ||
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
  if (!labels.includes(gift.name) || !labels.includes(price + '钻')) {
    unavailable.add(id);
    continue;
  }
  if (seen.has(id)) {
    const prior = gifts.find(g => g.id === id);
    if (prior.name !== gift.name || prior.price !== price) unavailable.add(id);
    continue;
  }
  seen.add(id);
  const icon = el.querySelector('img')?.currentSrc || gift.image?.urlList?.[0] || gift.image?.url_list?.[0];
  gifts.push({id, name: gift.name, price, icon: typeof icon === 'string' ? icon : ''});
}
for (const gift of gifts) {
  if (unavailable.has(gift.id)) gift.officialOnly = true;
}
`

type liveGiftReply struct {
	Gifts []LiveGift
	Error string
	HTTP  int
	Body  string
}

type roomEval func(context.Context, string) (any, error)

// The public list is for browsing. Only a plain one-diamond gift on the
// visible recommendation page can proceed to account-specific verification.
// Both passes use the same eligibility rules. No price or name fallback.
const liveGiftPages = `
const singleGifts = new Map();
const ordinarySingle = (page, g) =>
  giftNumber(page.page_type) === 1 && page.page_name === '推荐' &&
  giftNumber(g.diamond_count) === 1 && giftNumber(g.type) === 1 && giftNumber(g.item_type) === 1 &&
  g.is_locked === false && g.is_gray === false && giftNumber(g.lock_status ?? 0) === 0 &&
  giftNumber(g.gift_preview_info?.lock_status) === 0 &&
  !g.gift_preview_info?.block_scheme_url && !g.gift_preview_info?.block_toast &&
  g.for_fansclub === false && !g.fansclub_info && !g.for_first_recharge && !g.cny_gift &&
  !g.for_custom && !g.for_portal && !g.doodle && !g.naming_avatar && !g.send_extra_params &&
  [g.action_type, g.after_send_action, g.honor_level, g.noble_level, g.vip_level].every(n => giftNumber(n) === 0) &&
  !giftNumber(g.gift_offline_time) && !giftNumber(g.fans_club_level);
try {
  const url = new URL('/webcast/gift/list/', location.origin);
  url.search = new URLSearchParams({aid:'6383', app_name:'douyin_web', live_id:'1', device_platform:'web',
    language:'zh-CN', webcast_sdk_version:'2450', room_id:roomID, anchor_id:ownerID});
  const response = await fetch(url, {credentials:confirmed.catalog ? 'same-origin' : 'omit',
    cache:'no-store', redirect:'error', signal:AbortSignal.timeout(4000)});
  const result = response.ok && await response.json();
  if (result?.status_code === 0 && result.data) {
    const pages = Array.isArray(result.data.pages) ? result.data.pages : [];
    const categories = new Map();
    for (const page of [...pages, {display:true, page_name:'推荐', gifts:result.data.gifts}]) {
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
          // Distinct gifts can have the same name. Reject a conflicting
          // duplicate ID even if the first row passed all checks.
          const prior = singleGifts.get(id);
          if (unavailable.has(id) || prior === null || price !== 1 ||
              (page.page_type != null && !ordinarySingle(page, g)) ||
              (prior && prior.name !== g.name)) {
            singleGifts.set(id, null);
          } else if (page.page_type != null) {
            singleGifts.set(id, {id, name:g.name, price:1});
          }
        }
        if (!Number.isSafeInteger(price) || price <= 0 || ids.has(id)) continue;
        ids.add(id);
        const icon = g.image?.url_list?.[0] || g.icon?.url_list?.[0];
        if (category === '推荐' && seen.has(id)) {
          const bar = gifts.find(item => item.id === id);
          if (bar.name !== g.name || bar.price !== price) {
            bar.officialOnly = true;
            singleGifts.set(id, null);
          } else if (!bar.icon && typeof icon === 'string') bar.icon = icon;
          continue;
        }
        entries.push({id, name:g.name, price, icon:typeof icon === 'string' ? icon : '', category, officialOnly:true});
        if (gifts.length + entries.length >= 2048) break;
      }
      gifts.push(...entries.sort((a,b) => a.price - b.price));
      if (gifts.length >= 2048) break;
    }
    for (const item of gifts) {
      if (item.category === '推荐' && item.price === 1 && singleGifts.get(item.id)?.name === item.name) {
        item.catalog = true;
        item.officialOnly = false;
      }
    }
  } else if (confirmed.catalog) {
    return JSON.stringify({error:'无法核实当前账号的礼物信息，请刷新后重试'});
  }
} catch (_) {
  if (confirmed.catalog) return JSON.stringify({error:'无法核实当前账号的礼物信息，请刷新后重试'});
  // On a read failure the already verified shortcuts are still usable.
}
`

func ReadLiveGifts(ctx context.Context, eval roomEval, room Live) ([]LiveGift, error) {
	action := `return JSON.stringify({gifts});`
	if room.RoomID != "" && room.OwnerID != "" {
		action = liveGiftPages + action
	}
	result, err := evalLiveGifts(ctx, eval, room, LiveGift{}, action)
	if err != nil {
		return nil, err
	}
	if len(result.Gifts) == 0 {
		return nil, errors.New("抖音暂未提供可送礼物")
	}
	for i, g := range result.Gifts {
		result.Gifts[i].Icon = liveGiftIconURL(g.Icon)
	}
	return result.Gifts, nil
}

// ErrLiveGiftUnconfirmed means the request may have reached Douyin without a receipt.
var ErrLiveGiftUnconfirmed = errors.New("未收到送礼确认，请核对礼物记录或钻石余额")

// SendLiveGift submits one gift with the price just confirmed by the viewer.
func SendLiveGift(ctx context.Context, eval roomEval, room Live, gift LiveGift) error {
	for _, id := range []string{room.RoomID, room.OwnerID} {
		if n, err := strconv.ParseUint(id, 10, 64); err != nil || n == 0 {
			return errors.New("主播或直播间信息不完整")
		}
	}
	if gift.OfficialOnly || (!gift.Catalog && gift.Category != "") || gift.ID <= 0 || gift.Price <= 0 || gift.Name == "" {
		return errors.New("请选择礼物")
	}
	preflight := "const current = gifts.find(g => g.id === confirmed.ID);"
	if gift.Catalog {
		if gift.Price != 1 || gift.Category != "推荐" {
			return errors.New("礼物或价格已变化，请刷新后重新选择")
		}
		preflight = liveGiftPages + "const current = singleGifts.get(confirmed.ID);"
	}
	gift.Icon, gift.Category = "", "" // Display metadata never enters a confirmation.
	result, err := evalLiveGifts(ctx, eval, room, gift, preflight+`
if (!current || current.price !== confirmed.Price || current.name !== confirmed.Name || current.officialOnly) {
  return JSON.stringify({error: '礼物或价格已变化，请刷新后重新选择'});
}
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
`+liveGiftCatalog+action)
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
