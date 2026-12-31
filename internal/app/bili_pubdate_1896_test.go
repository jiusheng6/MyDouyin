package app

import (
	"context"
	"image/png"
	"os"
	"slices"
	"testing"
	"time"

	"douyin/internal/bili"
)

// #1896: a card without a publish time, as history and links open, gets it
// from the detail, between the danmaku count and the partition.
func TestBiliWatchHeaderShowsDetailPubDate(t *testing.T) {
	t.Parallel()
	pub := time.Date(2026, 12, 20, 18, 30, 0, 0, time.Local)
	for _, tc := range []struct{ name, card, detail, want string }{
		{"card keeps its own tag", "小丑牌", "单机游戏", "小丑牌"},
		{"empty detail tag", "小丑牌", "", "小丑牌"},
		{"tag from detail", "", "单机游戏", "单机游戏"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := &stubBiliService{loggedIn: true, account: bili.Account{MID: 1, Name: "测试号"}}
			a, tt := newBiliPlayingApp(t, svc)
			bp := a.bili.player
			bp.video.PubDate, bp.video.TName = time.Time{}, tc.card
			svc.detailFn = func(_ context.Context, bvid string) (bili.VideoDetail, error) {
				return bili.VideoDetail{
					Video: bili.Video{AID: 300, BVID: bvid, CID: 3001, Title: "全小丑战力量化评测", PubDate: pub, TName: tc.detail,
						Duration: 10 * time.Minute, Owner: bili.Author{MID: 9, Name: "测试UP"}, Stat: bili.Stat{View: 122000, Danmaku: 844}},
					Pages: []bili.Page{{CID: 3001, Index: 1, Duration: 10 * time.Minute}},
				}, nil
			}
			a.biliLoadDetail(bp)
			waitUntil(t, a, tt, "detail loaded", func() bool { return tt.HasText("弹幕 844") })
			tt.SetSize(1440, 900)
			tt.Frame()
			tt.Frame()
			texts := tt.Texts()
			i := slices.Index(texts, "弹幕 844")
			if i+2 >= len(texts) || texts[i+1] != "2026-12-20 18:30" || texts[i+2] != tc.want {
				t.Fatalf("header after the danmaku count = %q, want the publish time, then %q", texts[i:min(i+3, len(texts))], tc.want)
			}
			if out := os.Getenv("PUBDATE_PNG"); out != "" && tc.detail == "" {
				f, err := os.Create(out)
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				if err := png.Encode(f, tt.Image()); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
