package app

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"douyin/internal/tvbox"
)

// #1884: a live source's groups stand in a column beside their channels, on
// the 直播 page and in the player's drawer, which opens at the channel playing
// even when it was found by the filter.
func TestTVLiveMenuGroupsBesideChannels(t *testing.T) {
	names := []string{"央视频道", "卫视频道", "电影轮播", "体育赛事", "少儿动画", "音乐频道", "港澳台", "地方频道", "4K 超高清", "纪录片",
		"广播电台", "抖音直播", "虎牙一起看", "斗鱼一起看", "咪视界体育赛事直播", "国际新闻", "春晚合集", "其他"}
	svc := newFakeTVService()
	svc.groups = nil
	for i, name := range names {
		g := tvbox.LiveGroup{Name: name}
		for j := range 40 {
			ch := tvbox.LiveChannel{Name: fmt.Sprintf("%s %02d", name, j+1), Group: name, URLs: []string{fmt.Sprintf("http://good/%d-%d.m3u8", i, j)}}
			if j%3 == 0 {
				ch.URLs = append(ch.URLs, ch.URLs[0]+"?b")
			}
			g.Channels = append(g.Channels, ch)
		}
		svc.groups = append(svc.groups, g)
	}
	a, tt, _ := newTVTestApp(t, svc)
	tt.SetSize(1280, 800)
	shot := func(name string) {
		dir := os.Getenv("LIVE_MENU_SHOTS")
		if dir == "" {
			return
		}
		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	find := func(s string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(s)
		if !ok || r.W <= 0 || r.Y < 0 || r.Y+r.H > 800 {
			t.Fatalf("%q is not in view (%+v): %q", s, r, tt.Texts())
		}
		return r
	}
	a.switchMode(modeTVBox)
	a.tvAddSubscription("", "http://nas/t4/tok")
	waitTV(t, a, tt, "config", func() bool { return a.tv.loaded != nil })
	a.tvSelectRoot(tvRootLive)
	waitTV(t, a, tt, "live groups", func() bool { return a.tv.liveLoaded })
	tvFrames(a, tt, 3)

	first, second := find("卫视频道"), find("电影轮播")
	if first.X != second.X || second.Y <= first.Y {
		t.Fatalf("groups are not in a column: %+v, %+v", first, second)
	}
	click(t, tt, "电影轮播")
	tvFrames(a, tt, 2)
	if r := find("电影轮播 01"); r.X < second.X+second.W {
		t.Fatalf("channels %+v are not beside the groups %+v", r, second)
	}
	shot("desktop-page-1280")
	tt.SetSize(900, 640)
	tvFrames(a, tt, 2)
	shot("desktop-page-900")
	tt.SetSize(1280, 800)

	a.tv.liveFilter = "其他 30"
	tvFrames(a, tt, 2)
	shot("desktop-page-filter")
	click(t, tt, "其他 30")
	waitTV(t, a, tt, "playing", func() bool { return a.tv.player != nil && a.tv.player.pl.vp != nil })
	a.tv.player.drawerOpen = true
	a.tv.liveFilter = ""
	tvFrames(a, tt, 3)
	find("其他")
	a.tvOpenLive(svc.groups[11].Channels[29])
	waitTV(t, a, tt, "playing", func() bool { return a.tv.player.pl.vp != nil })
	a.tv.player.drawerOpen = true
	tvFrames(a, tt, 3)
	find("抖音直播 29") // beside the one playing, whose name the header shows too
	shot("desktop-drawer")

	click(t, tt, "虎牙一起看")
	tvFrames(a, tt, 2)
	click(t, tt, "虎牙一起看 02")
	waitTV(t, a, tt, "the picked channel", func() bool {
		return a.tv.player.channel.Name == "虎牙一起看 02" && a.tv.player.pl.vp != nil
	})
}
