package app

import (
	"cmp"
	"context"
	"fmt"
	"testing"

	"douyin/internal/bili"
)

// #1655: 动态's panel leads to every UP the account follows, listed in 我的
// down to the last page, each opening their space.
func TestBiliFollowings1655(t *testing.T) {
	svc := &stubBiliService{
		loggedIn: true,
		account:  bili.Account{MID: 77, Name: "测试号"},
		followingsFn: func(_ context.Context, mid int64, page int) ([]bili.SearchUser, bool, error) {
			if mid != 77 || page > 2 {
				return nil, false, fmt.Errorf("asked page %d of %d", page, mid)
			}
			return []bili.SearchUser{{MID: int64(page), Name: fmt.Sprintf("关注的人%d", page), Sign: "简介"}}, page == 1, nil
		},
	}
	a, tt, _ := newBiliTestApp(t, svc)
	tt.SetSize(1280, 800)
	a.switchMode(modeBili)
	tt.Frame()
	waitUntil(t, a, tt, "signed in", func() bool { return a.bili.authChecked && a.bili.signedIn })
	a.biliSelectRoot(biliRootDynamic)
	tt.Frame()
	click(t, tt, "我关注的 UP")
	waitUntil(t, a, tt, "both pages", func() bool {
		return tt.HasText("关注的人1") && tt.HasText("关注的人2") && tt.HasText("没有更多 UP 主了")
	})
	if tt.HasText("粉丝 0 · 投稿 0") {
		t.Fatal("the list gives counts the site did not")
	}

	for _, lang := range []string{"", langEnglish} { // the tab leaves the bar's buttons in a window at its least
		setUILang(lang)
		defer setUILang("")
		tt.SetSize(minWinW, minWinH)
		tt.Frame()
		shot(t, tt, "1655-"+cmp.Or(lang, "zh")+".png")
		if btn, ok := tt.Access(tl("刷新")); !ok || btn.Bounds.X+btn.Bounds.W >= minWinW {
			t.Fatalf("%q: 刷新 missing or clipped: %+v", lang, btn.Bounds)
		}
	}
	setUILang("")
	tt.Frame()

	click(t, tt, "关注的人2")
	if p := a.bili.top(); p == nil || p.space == nil || p.space.mid != 2 {
		t.Fatalf("a press on the UP opened %+v", p)
	}
}
