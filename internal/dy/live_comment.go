package dy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const LiveCommentLimit = 50

// ErrLiveCommentUnconfirmed means the write may have reached the room.
var ErrLiveCommentUnconfirmed = errors.New("没收到抖音的发送确认，请先查看互动栏再重试")

// ValidateLiveComment rejects invalid drafts before opening a room page.
func ValidateLiveComment(text string) error {
	n := utf8.RuneCountInString(strings.TrimSpace(text))
	if n == 0 || n > LiveCommentLimit {
		return fmt.Errorf("请输入 1 到 %d 个字", LiveCommentLimit)
	}
	if strings.ContainsAny(text, "\r\n") {
		return errors.New("直播评论请使用单行文字")
	}
	return nil
}

// SendLiveComment submits one plain-text comment through the official room
// page, whose scripts sign the same-origin request. It never retries a write.
// A receipt identifies an accepted submission. Only the room feed can
// establish that it has actually appeared in the chat.
func SendLiveComment(ctx context.Context, eval func(context.Context, string) (any, error), room Live, text string, pasted bool) (LiveMessage, error) {
	if room.Ended {
		return LiveMessage{}, ErrLiveEnded
	}
	if id, err := strconv.ParseUint(room.RoomID, 10, 64); err != nil || id == 0 || room.WebRID == "" {
		return LiveMessage{}, errors.New("直播间信息还没准备好")
	}
	text = strings.TrimSpace(text)
	if err := ValidateLiveComment(text); err != nil {
		return LiveMessage{}, err
	}
	args, _ := json.Marshal([]any{room.WebRID, room.RoomID, text, pasted})
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	value, err := eval(ctx, "const [webRID, roomID, text, pasted] = "+string(args)+`;
if (location.origin !== 'https://live.douyin.com' || location.pathname !== '/' + webRID ||
    document.readyState === 'loading' || window.bdms === null || typeof window.bdms !== 'object') {
  return JSON.stringify({error: '直播间还没准备好，请稍后再试'});
}
if (window.myDouyinSameRoom?.(roomID) !== true) {
  return JSON.stringify({error:'直播场次已变化，未发送。请刷新直播间'});
}
window.myDouyinWatchComment?.();
const url = new URL('/webcast/room/chat/', location.origin);
const ua = navigator.userAgent || '';
const browser = ua.match(/(Chrome|Firefox)\/([\d.]+)/) || ua.match(/(Version)\/([\d.]+).*Safari/);
const win = ua.match(/Windows NT (\d+)(?:\.0)?/);
const mac = ua.match(/Mac OS X ([\d_]+)/);
url.search = new URLSearchParams({
  aid: '6383', app_name: 'douyin_web', live_id: '1', device_platform: 'web',
  language: navigator.language, enter_from: window.__INVISIBLE_QUERY__?.enter_from_merge || 'link_share',
  cookie_enabled: navigator.cookieEnabled, screen_width: screen.width, screen_height: screen.height,
  browser_language: navigator.language, browser_platform: navigator.platform,
  browser_name: browser?.[1] === 'Version' ? 'Safari' : (browser?.[1] || ''),
  browser_version: browser?.[2] || '',
  os_name: win ? 'Windows' : mac ? 'Mac OS' : navigator.userAgentData?.platform || '',
  os_version: win?.[1] || mac?.[1]?.replaceAll('_', '.') || '',
  room_id: roomID, content: text, type: '0', rtf_content: '', paste_edit_method: pasted ? 'paste' : 'non_paste'
});
return await new Promise(resolve => {
  const req = new XMLHttpRequest();
  req.open('GET', url.href);
  req.withCredentials = true;
  req.timeout = 8000;
  req.setRequestHeader('Content-Type', 'application/json');
  // The room endpoint uses GET for a write. Never reuse an earlier receipt.
  req.setRequestHeader('Cache-Control', 'no-cache, no-store');
  req.onload = () => resolve(JSON.stringify({
    http: req.status, body: req.responseText,
    passport: req.getResponseHeader('x-tt-verify-passport-decision'),
    captcha: !!req.getResponseHeader('x-vc-bdturing-parameters')
  }));
  req.onerror = req.ontimeout = req.onabort = () => resolve('{}');
  req.send();
});`)
	encoded, _ := value.(string)
	var result struct {
		HTTP     int
		Body     string
		Error    string
		Passport string
		Captcha  bool
	}
	if err != nil || json.Unmarshal([]byte(encoded), &result) != nil {
		return LiveMessage{}, ErrLiveCommentUnconfirmed
	}
	switch {
	case result.Error != "":
		return LiveMessage{}, errors.New(result.Error)
	case passportDecision(result.Passport) != nil:
		return LiveMessage{}, ErrVerifyPassport
	case result.Captcha:
		return LiveMessage{}, ErrVerify
	case result.HTTP == 401:
		return LiveMessage{}, ErrNeedLogin
	case result.HTTP == 429:
		return LiveMessage{}, errors.New("发言过于频繁，请稍后再试")
	case result.HTTP != 200:
		return LiveMessage{}, ErrLiveCommentUnconfirmed
	}
	return liveCommentReceipt([]byte(result.Body))
}

func liveCommentReceipt(body []byte) (LiveMessage, error) {
	var reply struct {
		Code    *int   `json:"status_code"`
		Message string `json:"status_msg"`
		Data    struct {
			IDStr         string          `json:"msg_id_str"`
			ID            json.RawMessage `json:"msg_id"`
			SelfSeeStatus *int            `json:"content_self_see_status"`
			Content       string
			Prompts       string
			Toast         string
			User          struct {
				IDStr    string `json:"id_str"`
				ID       json.RawMessage
				Nickname string
			}
		}
	}
	if json.Unmarshal(body, &reply) != nil || reply.Code == nil {
		return LiveMessage{}, ErrLiveCommentUnconfirmed
	}
	if *reply.Code == 8 {
		return LiveMessage{}, ErrNeedLogin
	}
	if *reply.Code != 0 {
		for _, reason := range []string{reply.Data.Prompts, reply.Data.Toast, reply.Message} {
			if reason = strings.TrimSpace(reason); reason != "" {
				chars := []rune(reason)
				return LiveMessage{}, errors.New(string(chars[:min(len(chars), 100)]))
			}
		}
		switch *reply.Code {
		case 50001:
			return LiveMessage{}, errors.New("你在这个直播间被禁言了")
		case 50008:
			return LiveMessage{}, errors.New("评论超出抖音的字数限制")
		default:
			return LiveMessage{}, fmt.Errorf("抖音未接受评论（%d）", *reply.Code)
		}
	}
	id := liveCommentID(reply.Data.IDStr, reply.Data.ID)
	if id == 0 {
		return LiveMessage{}, ErrLiveCommentUnconfirmed
	}
	user := reply.Data.User
	msg := LiveMessage{ID: id, UserID: liveCommentID(user.IDStr, user.ID), User: user.Nickname, Text: reply.Data.Content}
	if reply.Data.SelfSeeStatus != nil {
		msg.HasSelfSeeStatus, msg.SelfSeeStatus = true, *reply.Data.SelfSeeStatus
	}
	return msg, nil
}

// Both IDs can exceed JavaScript's safe integer range. Prefer the string
// field, and decode the original response text without a float64 round trip.
func liveCommentID(str string, raw json.RawMessage) uint64 {
	if str == "" {
		var n json.Number
		if json.Unmarshal(raw, &n) != nil {
			return 0
		}
		str = n.String()
	}
	id, err := strconv.ParseUint(str, 10, 64)
	if err != nil {
		return 0
	}
	return id
}
