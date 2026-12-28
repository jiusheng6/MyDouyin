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

// As the platforms answered on 2026-12-27.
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
		{live.PlatformTwitch, "[]", ""},
	} {
		areas, err := h.Areas(t.Context(), tc.platform)
		if got := fmt.Sprint(areas); err != nil || got != tc.areas {
			t.Errorf("%s: areas %s, %v", tc.platform, got, err)
		}
		if len(areas) == 0 {
			continue
		}
		rooms, err := h.AreaRooms(t.Context(), tc.platform, areas[0].Children[0].ID)()
		if got := hotIDs(rooms); err != nil || got != tc.rooms {
			t.Errorf("%s: rooms %q, %v", tc.platform, got, err)
		}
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
