package huya

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"douyin/internal/live"
)

// huyaAreaGroups are the headings of Huya's 分类, by their bussType. Huya lists
// no rooms by them, only by the games in them.
var huyaAreaGroups = []struct{ id, name string }{
	{"1", "网游竞技"}, {"2", "单机热游"}, {"3", "手游休闲"}, {"8", "娱乐天地"},
}

// Areas are the games of Huya's 分类 under its headings, the most watched
// first.
func (p *Provider) Areas(ctx context.Context) ([]live.Area, error) {
	var out []live.Area
	for _, g := range huyaAreaGroups {
		body, err := p.getList(ctx, "https://live.cdn.huya.com/liveconfig/game/bussLive?bussType="+g.id)
		if err != nil {
			return nil, err
		}
		var list struct {
			Data []struct {
				ID   float64 `json:"gid"` // written 1.0
				Name string  `json:"gameFullName"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &list); err != nil {
			return nil, fmt.Errorf("huya: areas: %w", err)
		}
		group := live.Area{Name: g.name}
		for _, game := range list.Data {
			group.Children = append(group.Children, live.Area{ID: strconv.Itoa(int(game.ID)), Name: strings.TrimSpace(game.Name)})
		}
		if len(group.Children) > 0 {
			out = append(out, group)
		}
	}
	return out, nil
}

// HotRooms is a page, from 1, of the rooms on air by popularity, as Huya's
// 全部直播 lists them (120 a page), and whether more follow.
func (p *Provider) HotRooms(ctx context.Context, page int) ([]live.SearchRoom, bool, error) {
	return p.AreaRooms(ctx, "0", page)
}

func (p *Provider) getList(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", live.DesktopUA)
	req.Header.Set("Referer", huyaReferer)
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxPageBytes))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("huya: list HTTP %d", resp.StatusCode)
	}
	return body, nil
}

// AreaRooms is HotRooms for the game with this gid.
func (p *Provider) AreaRooms(ctx context.Context, area string, page int) ([]live.SearchRoom, bool, error) {
	body, err := p.getList(ctx, "https://live.huya.com/liveHttpUI/getLiveList?iGid="+area+"&iPageNo="+strconv.Itoa(page))
	if err != nil {
		return nil, false, err
	}
	var list struct {
		Rooms []struct {
			Room       int64  `json:"lProfileRoom"`
			Nick       string `json:"sNick"`
			Title      string `json:"sIntroduction"`
			RoomName   string `json:"sRoomName"`
			Game       string `json:"sGameFullName"`
			Screenshot string `json:"sScreenshot"`
			Avatar     string `json:"sAvatar180"`
			Viewers    int64  `json:"lTotalCount"`
		} `json:"vList"`
		TotalPage int `json:"iTotalPage"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, false, fmt.Errorf("huya: hot list: %w", err)
	}
	rooms := make([]live.SearchRoom, 0, len(list.Rooms))
	for _, r := range list.Rooms {
		if r.Room <= 0 {
			continue
		}
		nick := strings.TrimSpace(r.Nick)
		rooms = append(rooms, live.SearchRoom{
			Platform: live.PlatformHuya,
			RoomID:   strconv.FormatInt(r.Room, 10),
			Title:    strings.TrimSpace(firstNonEmpty(r.Title, r.RoomName, nick)),
			Anchor:   nick,
			Category: strings.TrimSpace(r.Game),
			Cover:    upgradeHTTPS(strings.TrimSpace(firstNonEmpty(r.Screenshot, r.Avatar))),
			Avatar:   upgradeHTTPS(strings.TrimSpace(r.Avatar)),
			Online:   r.Viewers,
			State:    live.StateLive,
		})
	}
	return rooms, page < list.TotalPage, nil
}
