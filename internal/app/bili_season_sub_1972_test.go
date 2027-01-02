package app

import (
	"context"
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
)

// keepShot keeps the picture of tt as name.png in MYDOUYIN_SHOTS.
func keepShot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("MYDOUYIN_SHOTS")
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

type seasonSubService struct {
	*stubBiliCollections
	on     bool
	err    error
	writes []string
}

func (s *seasonSubService) SeasonSubscribed(context.Context, string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.on, nil
}

func (s *seasonSubService) SubscribeSeason(_ context.Context, id int64, on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.writes = append(s.writes, fmt.Sprint(id, on))
	if s.err == nil {
		s.on = on
	}
	return s.err
}

func seasonSubApp(t *testing.T, sn *bili.Season) (*app, *ui.Tester, *seasonSubService) {
	t.Helper()
	a, tt := biliCollectionApp(t, sn, 1, 1)
	svc := &seasonSubService{stubBiliCollections: &stubBiliCollections{stubBiliService: a.bili.svc.(*stubBiliService)}}
	a.bili.svc = svc
	bp := a.bili.player
	a.biliOrderSeason(bp, false) // the question of the order answered
	bp.drawerOpen, bp.autoTab, bp.drawerTab = true, false, biliDrawerTabParts
	tt.Frame()
	tt.Frame()
	return a, tt, svc
}

// #1972: 订阅合集 over the side panel's 选集 subscribes to the 合集, says so for
// its other videos too, and has 我的's list of them read again.
func TestBiliSubscribeSeason1972(t *testing.T) {
	t.Parallel()
	a, tt, svc := seasonSubApp(t, biliDatedSeason(4, 1, 3, 2))
	click(t, tt, "订阅合集")
	if len(svc.writes) != 0 || !a.bili.loginOpen {
		t.Fatalf("signed out: wrote %v, login %v", svc.writes, a.bili.loginOpen)
	}
	a.biliCloseLogin()
	a.bili.signedIn = true
	a.bili.mine = newBiliMineState()
	a.bili.mine.collections.loaded = true
	tt.Frame()

	click(t, tt, "订阅合集")
	waitUntil(t, a, tt, "subscribed", func() bool { return tt.HasText("已订阅") })
	if a.bili.mine.collections.loaded {
		t.Error("我的 keeps the list from before")
	}
	a.biliPlaySeasonEpisodeFor(a.bili.player, a.bili.player.detail.Season.Episodes[2])
	waitBiliEpisode(t, a, tt, "BV1season0003")
	tt.Frame()
	if !tt.HasText("已订阅") {
		t.Errorf("the next video forgot: %q", tt.Texts())
	}

	svc.mu.Lock()
	svc.err = errors.New("请求错误")
	svc.mu.Unlock()
	click(t, tt, "已订阅")
	waitUntil(t, a, tt, "refused", func() bool { return tt.HasText("请求错误") })
	if tt.Frame(); !tt.HasText("已订阅") {
		t.Error("shows unsubscribed though B站 refused")
	}
	svc.mu.Lock()
	svc.err = nil
	svc.mu.Unlock()
	click(t, tt, "已订阅")
	waitUntil(t, a, tt, "unsubscribed", func() bool { return tt.HasText("订阅合集") })
	if got := fmt.Sprint(svc.writes); got != "[7 true 7 false 7 false]" {
		t.Errorf("wrote %s", got)
	}
}

// What the account already subscribes to reads so, and another account's
// does not carry over.
func TestBiliSeasonSubscribedBefore1972(t *testing.T) {
	t.Parallel()
	a, tt, svc := seasonSubApp(t, biliTestSeason(3))
	svc.on = true
	a.bili.signedIn = true
	tt.Frame()
	waitUntil(t, a, tt, "subscribed before", func() bool { return tt.HasText("已订阅") })
	svc.mu.Lock()
	svc.on = false
	svc.mu.Unlock()
	a.biliResetAccountViews(a.bili)
	waitUntil(t, a, tt, "the other account's", func() bool { return tt.HasText("订阅合集") })
}

// The head's one line holds its buttons at the panel's narrowest, in either
// language and theme.
func TestBiliSeasonHeadFits1972(t *testing.T) {
	defer uiEnglish.Store(uiEnglish.Load())
	for _, en := range []bool{false, true} {
		for _, dark := range []bool{false, true} {
			uiEnglish.Store(en)
			a, tt, svc := seasonSubApp(t, biliDatedSeason(4, 1, 3, 2))
			a.orbit.theme = onOff(dark, "dark", "light")
			a.bili.signedIn = true
			for _, w := range []float32{420, 300} {
				a.biliDrawerW = w
				for _, on := range []bool{false, true} {
					svc.on = on
					a.bili.seasonSubs = nil
					tt.Frame()
					want := tl(onOff(on, "已订阅", "订阅合集"))
					waitUntil(t, a, tt, want, func() bool { return tt.HasText(want) })
					tt.Frame()
					sub, _ := tt.Access(want)
					order, ok := tt.Access(tl("按发布时间"))
					drawerRight := float32(1440)
					if !ok || sub.Bounds.H > 24 || sub.Bounds.Y != order.Bounds.Y || order.Bounds.X+order.Bounds.W > sub.Bounds.X || sub.Bounds.X+sub.Bounds.W > drawerRight-10 {
						t.Errorf("en %v, %v wide: order %+v, subscribe %+v", en, w, order.Bounds, sub.Bounds)
					}
					keepShot(t, tt, fmt.Sprintf("1972-%s-%s-%v-%s", onOff(on, "subscribed", "subscribe"), onOff(dark, "dark", "light"), w, onOff(en, "en", "zh")))
				}
			}
		}
	}
}
