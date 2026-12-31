package huya

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"douyin/internal/live"
)

// followPages bounds one read of the follow list.
const followPages = 50

// wupNotSignedIn is the code huyauserui answers a login it does not take with.
const wupNotSignedIn = 905

// FollowedLive lists the rooms on air the signed-in account follows, from
// huyauserui.getUserSubscribeToInfoList as www.huya.com/myfollow reads it:
// pages from 0, the account named by its cookies in the request (#1793).
func (p *Provider) FollowedLive(ctx context.Context) ([]live.RoomStatus, error) {
	auth, _ := parseChatAuth(p.cookieFunc())
	var rooms []live.RoomStatus
	for page := range int64(followPages) {
		rsp, err := p.followPage(ctx, auth, page)
		if err != nil {
			return nil, err
		}
		items, _ := tarsReadListBytes(rsp, 1)
		for _, item := range items {
			var f tarsFields
			tarsReadFields(item, &f)
			if on, _ := f.getInt(9); on == 0 {
				continue
			}
			id, _ := f.getInt(5)
			room := live.RoomStatus{
				Platform: live.PlatformHuya, RoomID: strconv.FormatInt(id, 10),
				State: live.StateLive, CheckedAt: p.now(),
			}
			room.RealRoomID = room.RoomID
			room.Anchor, _ = f.getStr(2)
			room.Avatar, _ = f.getStr(4)
			room.Category, _ = f.getStr(11)
			room.Title, _ = f.getStr(12)
			room.Cover, _ = f.getStr(13)
			rooms = append(rooms, room)
		}
		var f tarsFields
		tarsReadFields(rsp, &f)
		total, _ := f.getInt(2)
		size, _ := f.getInt(3)
		if len(items) == 0 || (page+1)*size >= total {
			break
		}
	}
	return rooms, nil
}

// followPage is one page's GetUserSubscribeToInfoListRsp.
func (p *Provider) followPage(ctx context.Context, auth chatAuth, page int64) ([]byte, error) {
	arg := tarsWriteStruct(nil, 0, auth.userID())
	arg = TarsWriteInt(arg, 1, page)
	frame := encodeWup("huyauserui", "getUserSubscribeToInfoList", "tReq", tarsWriteStruct(nil, 0, arg), chatRequestID.Add(1))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.wupURL, bytes.NewReader(frame))
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", live.DesktopUA)
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Origin", "https://www.huya.com")
	req.Header.Set("Referer", huyaReferer)
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, MaxDecompressedBytes))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK || len(raw) < 4 {
		return nil, fmt.Errorf("虎牙关注接口 HTTP %d", resp.StatusCode)
	}
	var pkt, ret, wrap tarsFields
	tarsReadFields(raw[4:], &pkt)
	buf, _ := pkt.getBytes(7)
	args := tarsReadBytesMap(buf)
	tarsReadFields(args[""], &ret)
	switch code, _ := ret.getInt(0); code {
	case 0:
	case wupNotSignedIn:
		return nil, errors.New("虎牙登录已过期")
	default:
		return nil, fmt.Errorf("虎牙关注接口返回 %d", code)
	}
	tarsReadFields(args["tRsp"], &wrap)
	rsp, ok := wrap.getBytes(0)
	if !ok {
		return nil, errors.New("虎牙关注接口返回了无法识别的内容")
	}
	return rsp, nil
}
