package core

import (
	"cmp"
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"douyin/internal/hg"
)

// slowHG1148 is hg1122Service with its playback, seasons and recommendations
// each answering after delay, as 红果's do over a phone's network; seasons
// after seasonsDelay when set.
type slowHG1148 struct {
	*fakeHG1122
	delay, seasonsDelay time.Duration
}

func (s slowHG1148) ResolvePlayback(ctx context.Context, id string) (hg.Playback, error) {
	time.Sleep(s.delay)
	return s.fakeHG1122.ResolvePlayback(ctx, id)
}

func (s slowHG1148) Seasons(ctx context.Context, id string) ([]hg.Season, error) {
	time.Sleep(cmp.Or(s.seasonsDelay, s.delay))
	return s.fakeHG1122.Seasons(ctx, id)
}

func (s slowHG1148) SeriesRecommend(ctx context.Context, id string) ([]hg.Series, error) {
	time.Sleep(s.delay)
	return s.fakeHG1122.SeriesRecommend(ctx, id)
}

func slowHG1148Service(t *testing.T) slowHG1148 {
	svc := hg1122Service(t)
	svc.seasonsByID["solo"] = []hg.Season{
		{SeriesID: "solo", Title: "单季剧", EpisodeCount: 2, ReleaseStatus: hg.ReleaseFinished, Current: true},
		{SeriesID: "solo2", Title: "单季剧 第二季", EpisodeCount: 2, ReleaseStatus: hg.ReleaseReleased},
	}
	return slowHG1148{fakeHG1122: svc, delay: 400 * time.Millisecond}
}

// #1148: seasons slower than the stream (on 红果 they take about a second)
// do not hold the first episode; its 第 N/M 季 shows from the next one on.
func TestHongguoSlowSeasonsDoNotHoldTheFirstEpisode1148(t *testing.T) {
	svc := slowHG1148Service(t)
	svc.delay, svc.seasonsDelay = 0, 600*time.Millisecond
	swap(t, &newHGService, func(hg.Config) (hg.Service, error) { return svc, nil })
	c := startCore(t, Config{})

	start := time.Now()
	first, _ := playAndFetch(t, c, PlayRequest{Source: ModeHongguo, ID: "s2"})
	if took := time.Since(start); took > 300*time.Millisecond {
		t.Fatalf("the first episode took %v, waiting on the seasons", took)
	}
	if first.Drama == nil || first.Drama.SeasonNumber != 0 || first.Drama.Score != "9.2" {
		t.Fatalf("first episode plays with %+v, want its score and no season yet", first.Drama)
	}
	time.Sleep(svc.seasonsDelay)
	next, _ := playAndFetch(t, c, PlayRequest{Source: ModeHongguo, ID: "s2", EpisodeIndex: 0})
	if next.Drama == nil || next.Drama.SeasonNumber != 2 || next.Drama.SeasonCount != 3 {
		t.Fatalf("the next play has %+v, want 第 2/3 季", next.Drama)
	}
}

// #1148: the drama player asks only for the episodes and where to resume,
// so it starts without waiting on 相关 and seasons a detail page shows.
func TestHongguoPlayerDetailSkipsRelated1148(t *testing.T) {
	svc := slowHG1148Service(t)
	swap(t, &newHGService, func(hg.Config) (hg.Service, error) { return svc, nil })
	c := startCore(t, Config{})

	var d Detail
	start := time.Now()
	if code := call(t, c, "GET", "/api/v1/modes/hongguo/detail?id=s2&episodesOnly=1", nil, &d); code != http.StatusOK {
		t.Fatalf("detail HTTP %d", code)
	}
	if took := time.Since(start); took > 250*time.Millisecond {
		t.Fatalf("the player's detail took %v, waiting on what it does not show", took)
	}
	if len(d.Routes) != 1 || len(d.Routes[0].Episodes) != 2 || d.Card.ID != "s2" {
		t.Fatalf("the player's detail = %+v, want s2 with its 2 episodes", d)
	}
}

// #1148: on a season's last episode the next season is looked up while the
// stream opens, not after it, and only once.
func TestHongguoPlayLooksUpTheNextSeasonBesideTheStream1148(t *testing.T) {
	svc := slowHG1148Service(t)
	swap(t, &newHGService, func(hg.Config) (hg.Service, error) { return svc, nil })
	c := startCore(t, Config{})

	// solo goes on to its second season; s2's third is not out yet.
	for id, next := range map[string]string{"solo": "solo2", "s2": ""} {
		asked := svc.seasons.Load()
		start := time.Now()
		session, _ := playAndFetch(t, c, PlayRequest{Source: ModeHongguo, ID: id, EpisodeIndex: 1})
		if took := time.Since(start); took > 700*time.Millisecond {
			t.Errorf("%s: its last episode took %v to play, the seasons waited for after the stream", id, took)
		}
		switch got := session.NextCard; {
		case got == nil && next != "":
			t.Errorf("%s: last episode has no next, want %q", id, next)
		case got != nil && (got.ID != next || got.Episode != 1):
			t.Errorf("%s: last episode's next = %+v, want %q from its first episode", id, got, next)
		}
		if n := svc.seasons.Load() - asked; n != 1 {
			t.Errorf("%s: seasons asked %d times, want once", id, n)
		}
	}
}

// slowHistory1148 is an account whose watch history takes delay to read.
type slowHistory1148 struct {
	*fakeHGSyncAccount
	delay time.Duration
	once  *sync.Once
}

func (a slowHistory1148) CloudHistory(ctx context.Context, bookType, offset, limit int) (hg.CloudHistoryPage, error) {
	a.once.Do(func() { time.Sleep(a.delay) })
	return a.fakeHGSyncAccount.CloudHistory(ctx, bookType, offset, limit)
}

// #1148: signed in, the account's history syncs while the stream opens; the
// player still resumes where the account left off.
func TestHongguoPlaySyncsHistoryBesideTheStream1148(t *testing.T) {
	svc := slowHG1148Service(t)
	acct := &fakeHGSyncAccount{cloudHistory: []hg.CloudProgress{{Series: hg.Series{ID: "solo"}, EpisodeID: "e1", EpisodeIndex: 1, Position: 30 * time.Second, UpdatedAt: time.Now()}}}
	acct.signedIn.Store(true)
	swap(t, &newHGService, func(hg.Config) (hg.Service, error) { return svc, nil })
	swap(t, &newHGAccount, func(hg.Service, string) hgAccount { return slowHistory1148{acct, svc.delay, &sync.Once{}} })
	c := startCore(t, Config{})

	start := time.Now()
	session, _ := playAndFetch(t, c, PlayRequest{Source: ModeHongguo, ID: "solo"})
	if took := time.Since(start); took > 700*time.Millisecond {
		t.Fatalf("signed in, the first episode took %v to play, the history synced before the stream opened", took)
	}
	if session.ResumePositionSec != 30 {
		t.Fatalf("resumes at %d s, want the account's 30 s", session.ResumePositionSec)
	}
}
