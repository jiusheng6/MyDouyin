package app

import (
	"errors"
	"fmt"
	"testing"

	"douyin/internal/dy"
	livepkg "douyin/internal/live"
)

// 19+ comes second among the hall's tabs and its rooms say so before their
// titles; a platform that wants an adult's account says that (#2005).
func TestLiveHallAdult(t *testing.T) {
	t.Parallel()
	env := newMyLiveTestEnv(t)
	var denied error
	list := func(p livepkg.Platform, area string) dy.Pager[livepkg.SearchRoom] {
		done := false
		return func() (out []livepkg.SearchRoom, err error) {
			if done || area != "" && denied != nil {
				return nil, denied
			}
			done = true
			for i := range 12 {
				out = append(out, livepkg.SearchRoom{
					Platform: p, RoomID: fmt.Sprintf("bj%d", i), Title: fmt.Sprintf("%d일차) 새해 복 많이 받으세요 모두 모두", i), Anchor: fmt.Sprintf("主播%d", i),
					Cover: fmt.Sprintf("https://img/%d", i%10), Avatar: fmt.Sprintf("https://img/%d", (i+3)%10), Online: int64(900 - i), State: livepkg.StateLive, IsAdult: area != "" || i%3 == 1,
				})
			}
			return out, nil
		}
	}
	env.backend.hotFn = func(p livepkg.Platform) dy.Pager[livepkg.SearchRoom] { return list(p, "") }
	env.backend.areaFn = list
	env.backend.areas = []livepkg.Area{livepkg.AdultArea, {ID: "1", Name: "토크/캠방"}}
	env.a.switchMode(modeLive)
	env.settle()
	l := env.a.ml
	hallTestImages(l)
	click := func(label string) {
		t.Helper()
		if err := env.tt.Click(label); err != nil {
			t.Fatalf("%s: %v in %q", label, err, env.tt.Texts())
		}
		env.settle()
	}
	badges := func() (n int) {
		for _, s := range env.tt.Texts() {
			if s == "19+" {
				n++
			}
		}
		return n
	}
	click("打开直播大厅")
	env.a.livePickHallPlatform(l, livepkg.PlatformSOOP)
	env.settle()
	shotTo(t, env.tt, "2005-hall-light")
	mixed := badges() // the tab and some of the cards
	first, _ := env.tt.Find("推荐")
	adult, ok := env.tt.Find("19+")
	talk, _ := env.tt.Find("토크/캠방")
	if !ok || mixed < 3 || first.X >= adult.X || adult.X >= talk.X {
		t.Fatalf("%d marks, the tabs at %v, %v, %v", mixed, first, adult, talk)
	}
	env.a.livePickArea(l, []livepkg.Area{livepkg.AdultArea})
	env.settle()
	if n := badges(); n <= mixed {
		t.Fatalf("%d marks with only 19+ rooms, %d among others", n, mixed)
	}
	env.a.orbit.theme = "dark"
	env.settle()
	shotTo(t, env.tt, "2005-hall-19-dark")

	denied = fmt.Errorf("soop: %w", livepkg.ErrAdultLogin)
	env.a.liveReloadHall(l)
	env.settle()
	if want := "平台只向已登录并完成成人认证的账号列出 19+ 直播，请在「账号」里登录后刷新"; !env.tt.HasText(want) || !errors.Is(l.hall.rooms.err, denied) {
		t.Fatalf("no %q in %q", want, env.tt.Texts())
	}
	shotTo(t, env.tt, "2005-hall-19-login")
}
