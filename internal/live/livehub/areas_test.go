package livehub

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"douyin/internal/dy"
	"douyin/internal/live"
)

type areaUpstream struct{}

// Based on public responses from 2026-12-27 and 2026-12-31.
func (areaUpstream) RoundTrip(r *http.Request) (*http.Response, error) {
	body, code := "", http.StatusOK
	switch r.URL.String() {
	case "https://live.cdn.huya.com/liveconfig/game/bussLive?bussType=1":
		body = `{"status":200,"data":[{"gid":1.0,"gameFullName":"英雄联盟","bussType":1.0}]}`
	case "https://live.cdn.huya.com/liveconfig/game/bussLive?bussType=2", "https://live.cdn.huya.com/liveconfig/game/bussLive?bussType=3", "https://live.cdn.huya.com/liveconfig/game/bussLive?bussType=8":
		body = `{"status":200,"data":[]}`
	case "https://live.huya.com/liveHttpUI/getLiveList?iGid=1&iPageNo=1":
		body = `{"vList":[{"lProfileRoom":707,"sNick":"AmazingJ"}],"iTotalPage":1}`
	case "https://m.douyu.com/api/cate/list":
		body = `{"code":0,"data":{"cate1Info":[{"cate1Id":1,"cate1Name":"网游竞技"}],"cate2Info":[{"cate1Id":1,"cate2Id":270,"cate2Name":"热门游戏"}]}}`
	case "https://www.douyu.com/gapi/rkc/directory/mixListV1/2_270/1":
		body = `{"code":0,"data":{"rl":[{"type":1,"rid":100,"nn":"斗鱼吃鸡赛事"}]}}`
	case "https://gql.twitch.tv/gql":
		raw, _ := io.ReadAll(r.Body)
		if strings.Contains(string(raw), "games(first:") {
			body = `{"data":{"games":{"edges":[{"node":{"id":"509658","displayName":"Just Chatting"}}]}}}`
		} else if strings.Contains(string(raw), "509658") {
			body = `{"data":{"game":{"streams":{"edges":[{"node":{"broadcaster":{"login":"guest","stream":{"title":"chat"}}}}]}}}}`
		}
	case "https://kick.com/api/v1/subcategories?limit=50":
		body = `{"data":[{"slug":"minecraft","name":"Minecraft"}]}`
	case "https://kick.com/stream/livestreams/en?page=1&limit=30&subcategory=minecraft":
		body = `{"data":[{"channel":{"slug":"player"},"is_live":true,"categories":[{"slug":"minecraft"}]}]}`
	case "https://api-live.sooplive.com/api/v1/live/broadcast-main-list?lang=ko_KR&orderType=view_cnt&pageNo=1&selectType=action&selectValue=all":
		body = `{"data":{"broadcasts":[{"broadCateNo":"00040066","categoryName":"PUBG"}]}}`
	case "https://api-live.sooplive.com/api/v1/live/broadcast-main-list?lang=ko_KR&orderType=view_cnt&pageNo=1&selectType=cate&selectValue=00040066":
		body = `{"data":{"broadcasts":[{"userId":"streamer","categoryName":"PUBG"}]}}`
	case "https://api-live.sooplive.com/api/v1/live/broadcast-main-list?actionType=3&lang=ko_KR&orderType=view_cnt&pageNo=1&selectType=action&selectValue=all":
		body = `{"data":{"broadcasts":[{"userId":"grownup","broadGrade":19}]}}`
	default:
		code = http.StatusNotFound
	}
	return &http.Response{StatusCode: code, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func TestAreasLeadToTheirRooms(t *testing.T) {
	h, err := New(Config{HTTPClient: &http.Client{Transport: areaUpstream{}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		platform     live.Platform
		areas, rooms string
	}{
		{live.PlatformHuya, "[{ 网游竞技 [{1 英雄联盟 []}]}]", "huya:707"},
		{live.PlatformDouyu, "[{1_1 网游竞技 [{2_270 热门游戏 []}]}]", "douyu:100"},
		{live.PlatformSOOP, "[{adult 19+ []} {00040066 PUBG []}]", "soop:grownup"},
		{live.PlatformTwitch, "[{509658 Just Chatting []}]", "twitch:guest"},
		{live.PlatformKick, "[{minecraft Minecraft []}]", "kick:player"},
	} {
		areas, err := h.Areas(t.Context(), tc.platform)
		if got := fmt.Sprint(areas); err != nil || got != tc.areas {
			t.Errorf("%s: areas %s, %v", tc.platform, got, err)
		}
		if len(areas) == 0 {
			continue
		}
		area := areas[0]
		if len(area.Children) > 0 {
			area = area.Children[0]
		}
		rooms, err := h.AreaRooms(t.Context(), tc.platform, area.ID)()
		if got := hotIDs(rooms); err != nil || got != tc.rooms {
			t.Errorf("%s: rooms %q, %v", tc.platform, got, err)
		}
	}
}

// A SOOP category's rooms are not marked 19+ (#2005).
func TestSOOPCategoryRoomsAreNotAdult(t *testing.T) {
	h, err := New(Config{HTTPClient: &http.Client{Transport: areaUpstream{}}})
	if err != nil {
		t.Fatal(err)
	}
	if rooms, err := h.AreaRooms(t.Context(), live.PlatformSOOP, "00040066")(); err != nil || len(rooms) != 1 || rooms[0].IsAdult {
		t.Errorf("SOOP category: %+v, %v", rooms, err)
	}
}

// Douyin's list of a partition asks for the top one it is under as well.
func TestDouyinAreaKeepsItsTopPartition(t *testing.T) {
	game := dy.LivePartition{ID: "103", Type: 4}
	shooters, delta := dy.LivePartition{ID: "1", Type: 1}, dy.LivePartition{ID: "1011032", Type: 1}
	areas := douyinAreas([]dy.LiveCategory{{Partition: game, Children: []dy.LiveCategory{{Partition: shooters, Children: []dy.LiveCategory{{Partition: delta}}}}}}, "")
	if top, sub := douyinPartitions(areas[0].ID); top != game || sub != (dy.LivePartition{}) {
		t.Errorf("游戏: %+v under %+v", sub, top)
	}
	if top, sub := douyinPartitions(areas[0].Children[0].Children[0].ID); top != game || sub != delta {
		t.Errorf("三角洲行动: %+v under %+v", sub, top)
	}
}
