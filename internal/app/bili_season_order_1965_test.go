package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
)

const seasonAsk1965 = "检测到本合集顺序与发布时间不一致，是否按发布时间重排？"

// biliDatedSeason is a 合集 whose episodes came out on the given days, 0 for
// one B站 gives no time for.
func biliDatedSeason(days ...int) *bili.Season {
	sn := biliTestSeason(len(days))
	for i, d := range days {
		if d > 0 {
			sn.Episodes[i].PubDate = time.Date(2026, 12, d, 20, 0, 0, 0, time.Local)
		}
	}
	return sn
}

// stepTo1965 presses 下一集 and waits for the video it should go to.
func stepTo1965(t *testing.T, a *app, tt *ui.Tester, bvid string) {
	t.Helper()
	tt.Key(0, ui.KeyN)
	waitBiliEpisode(t, a, tt, bvid)
	tt.Frame()
	if tt.HasText(seasonAsk1965) {
		t.Fatalf("asked again at %s", bvid)
	}
}

// #1965: a 合集 out of order of publish time asks once whether to sort it. 是
// has 下一集 and 连播 go by publish time; 选集 goes back to B站's order.
func TestBiliSeasonByPublishTime1965(t *testing.T) {
	t.Parallel()
	sn := biliDatedSeason(4, 1, 3, 2)
	for i, ep := range biliTestSeason(60).Episodes[4:] { // long enough for the side panel's list to scroll
		ep.PubDate = time.Date(2027, 1, 1+i, 20, 0, 0, 0, time.Local)
		sn.Episodes = append(sn.Episodes, ep)
	}
	a, tt := biliCollectionApp(t, sn, 1, 1) // opened at the oldest
	a.biliAutoNext = true
	if !tt.HasText(seasonAsk1965) {
		t.Fatalf("not asked: %q", tt.Texts())
	}
	click(t, tt, "是，重排")
	tt.Frame()
	if tt.HasText(seasonAsk1965) {
		t.Fatal("still asking after 是")
	}
	stepTo1965(t, a, tt, "BV1season0004") // the 2nd of December

	vp := a.bili.player.pl.vp.(*fakeHGVideoPlayer)
	vp.setPos(vp.Duration())
	tt.Frame()
	waitBiliEpisode(t, a, tt, "BV1season0003") // 连播 to the 3rd
	tt.Frame()
	if tt.HasText(seasonAsk1965) {
		t.Fatal("asked again after 连播")
	}

	click(t, tt, "选集列表")
	tt.Frame()
	click(t, tt, "恢复原序")
	tt.Frame()
	stepTo1965(t, a, tt, "BV1season0004") // after it in B站's order
	a.bili.player.drawerOpen, a.bili.player.drawerTab = true, biliDrawerTabParts
	tt.Move(10, 300)
	tt.Advance(time.Second)
	tt.Frame()
	click(t, tt, "按发布时间") // the side panel's
	tt.Frame()
	stepTo1965(t, a, tt, "BV1season0003")

	a.biliPlaySeasonEpisodeFor(a.bili.player, sn.Episodes[40])
	waitBiliEpisode(t, a, tt, "BV1season0041")
	tt.Frame()
	tt.Frame()
	click(t, tt, "恢复原序") // in reach far down the list
	tt.Frame()
	if a.bili.player.season.byDate {
		t.Fatal("恢复原序 in the side panel did nothing")
	}
}

func TestBiliSeasonOrderKept1965(t *testing.T) {
	t.Parallel()
	for _, answer := range []string{"否，保持原序", ""} {
		a, tt := biliCollectionApp(t, biliDatedSeason(3, 2, 1), 0, 1) // newest first
		if !tt.HasText(seasonAsk1965) {
			t.Fatalf("not asked: %q", tt.Texts())
		}
		if answer == "" {
			tt.Key(0, ui.KeyEscape)
		} else {
			click(t, tt, answer)
		}
		tt.Frame()
		stepTo1965(t, a, tt, "BV1season0002")
		stepTo1965(t, a, tt, "BV1season0003")
	}
}

// Nothing is asked of a 合集 in order, of one with a time missing, or over a
// 播放列表, which has its own order.
func TestBiliSeasonOrderNotAsked1965(t *testing.T) {
	t.Parallel()
	for name, sn := range map[string]*bili.Season{
		"in order": biliDatedSeason(1, 2, 2, 3), "no time": biliDatedSeason(3, 0, 1),
	} {
		_, tt := biliCollectionApp(t, sn, 0, 1)
		if tt.HasText(seasonAsk1965) {
			t.Errorf("%s: asked", name)
		}
		click(t, tt, "选集列表")
		tt.Frame()
		if tt.HasText("按发布时间") {
			t.Errorf("%s: offers another order", name)
		}
	}

	sn := biliDatedSeason(3, 2, 1)
	a, tt := biliCollectionApp(t, sn, 0, 1)
	click(t, tt, "否，保持原序")
	a.biliSeasonByDate = nil
	var items []bili.Video
	for _, ep := range sn.Episodes {
		items = append(items, bili.Video{AID: ep.AID, BVID: ep.BVID, CID: ep.CID, Title: ep.Title, Duration: time.Minute})
	}
	a.biliOpenCollectionPlaylist(bili.Collection{ID: 7, Title: "跑跑合集"}, items, 1, biliPlayOrderSeq)
	waitBiliEpisode(t, a, tt, "BV1season0002")
	tt.Frame()
	if tt.HasText(seasonAsk1965) {
		t.Error("asked over a 播放列表")
	}
}
