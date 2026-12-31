package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
)

// The music shares the author's line (#1730): with it the caption is as tall
// as without, whatever else the caption has, and it stays clear of the author
// and of the rail, down to a narrow window.
func TestDyMusicAddsNoCaptionLine1730(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		v    dy.Video
	}{
		{"简介", dy.Video{Desc: "傍晚的海边"}},
		{"无简介", dy.Video{}},
		{"简介和合集", dy.Video{Desc: "傍晚的海边", Mix: dy.Mix{ID: "m1", Name: "海边日记里名字特别长长长长长长长长长长长长长长长长的合集", Episode: 2, Updated: 8}}},
		{"共创和发布地", dy.Video{Desc: "傍晚的海边", Place: "浙江", CoCreators: []dy.CoCreator{{Name: "乙"}}}},
	} {
		for _, size := range [][2]int{{1280, 720}, {520, 480}} {
			for _, full := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%d/全屏%v", tc.name, size[0], full), func(t *testing.T) {
					top := func(m dy.Music) (ui.Rect, *ui.Tester) {
						feed := stub("推荐", 1)
						v := tc.v
						v.ID, v.Author, v.Created, v.Music = "1", "一位名字特别特别长的短视频作者", time.Now().Add(-17*time.Hour), m
						feed.list[0].v = v
						a := withRoots(&app{pages: []*page{feed}, theater: full, paused: true})
						tt := newTesterSized(a, size[0], size[1])
						tt.Move(float32(size[0])/2, float32(size[1])/2)
						tt.Frame()
						tt.Frame()
						author, ok := tt.Find("@" + v.Author)
						if !ok {
							t.Fatalf("no author: %q", tt.Texts())
						}
						return author, tt
					}
					without, _ := top(dy.Music{})
					with, tt := top(dy.Music{ID: "77", Title: "@一位名字特别特别长的短视频作者创作的原声"})
					shotMusic1481(t, tt, fmt.Sprintf("1730-%s-%d-%v", tc.name, size[0], full))
					if with.Y != without.Y || with.H != without.H {
						t.Fatalf("author at %+v with the music, %+v without", with, without)
					}
					play, ok := tt.Access("听配乐")
					star, starOK := tt.Access("收藏音乐")
					more, moreOK := tt.Access("更多")
					if !ok || !starOK || !moreOK {
						t.Fatalf("music %v, star %v, rail %v: %q", ok, starOK, moreOK, tt.Texts())
					}
					p, s := play.Bounds, star.Bounds
					if p.X < with.X+with.W || p.W < 14 || p.X+p.W > s.X || s.X+s.W > more.Bounds.X {
						t.Fatalf("author %+v, music %+v, star %+v, rail %+v", with, p, s, more.Bounds)
					}
				})
			}
		}
	}
}
