package app

import (
	"cmp"
	"context"
	"fmt"
	"testing"
	"time"

	"douyin/internal/hg"
)

// #1895: episode 17, 1:01 long, left at 0:57 with 返回 went back to its start
// from 继续观看. It goes on from 0:57, from a drama's card of several seasons,
// a season's own card and 最近观看, and also when the account has the episode's
// end from an earlier watch. So does one 1:24 long left at 1:21 (#1921). Left
// in its last moment or played to its end, it starts over.
func TestHGResumesNearAnEpisodesEnd1895(t *testing.T) {
	t.Parallel()
	s8 := hg.Series{ID: "s8", AlbumID: "al", Title: "谁让这个文盲修仙的第八季", EpisodeCount: 20}
	s9 := hg.Series{ID: "s9", AlbumID: "al", Title: "谁让这个文盲修仙的第九季", EpisodeCount: 20}
	for _, tc := range []struct {
		name       string
		tab        int
		grouped    bool
		cloudEnd   bool
		dur        time.Duration // 1:01 if zero
		left, want time.Duration
	}{
		{name: "我的追剧, seasons folded", grouped: true, left: 57 * time.Second, want: 57 * time.Second},
		{name: "我的追剧, one season", left: 57 * time.Second, want: 57 * time.Second},
		{name: "最近观看", tab: 1, grouped: true, left: 57 * time.Second, want: 57 * time.Second},
		{name: "ended in the account before", grouped: true, cloudEnd: true, left: 57 * time.Second, want: 57 * time.Second},
		{name: "3 seconds left", grouped: true, dur: 84 * time.Second, left: 81 * time.Second, want: 81 * time.Second},
		{name: "3 seconds left, ended in the account before", grouped: true, cloudEnd: true, dur: 84 * time.Second, left: 81 * time.Second, want: 81 * time.Second},
		{name: "last moment", grouped: true, left: 60 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dur := cmp.Or(tc.dur, 61*time.Second)
			eps := func(id string) []hg.Episode {
				out := make([]hg.Episode, 20)
				for i := range out {
					out[i] = hg.Episode{ID: fmt.Sprintf("%s-%d", id, i+1), Index: i + 1, Duration: dur}
				}
				return out
			}
			svc := &playerStubHGService{
				stubHGService: stubHGService{episodesFn: func(_ context.Context, id string) ([]hg.Episode, error) { return eps(id), nil }},
				resolveFn: func(_ context.Context, id string) (hg.Playback, error) {
					return hg.Playback{EpisodeID: id, Duration: dur, ExpiresAt: time.Now().Add(time.Hour),
						Streams: []hg.Stream{{Definition: "720p", Codec: "h264", URL: "https://cdn.example/" + id + ".mp4"}}}, nil
				},
			}
			a, tt, _, _ := newHGPlayerTestEnv(t, svc, dur)
			a.switchMode(modeHongguo)
			tt.Frame()
			h := a.hg
			follow := []hg.Series{s9}
			if tc.grouped {
				follow = append(follow, s8)
				if err := h.hist.RecordProgress(s8, eps("s8")[19], dur); err != nil {
					t.Fatal(err)
				}
			}
			for _, s := range follow {
				if _, err := h.hist.ToggleFavorite(s); err != nil {
					t.Fatal(err)
				}
			}
			if err := h.hist.RecordProgress(s9, eps("s9")[16], 10*time.Second); err != nil {
				t.Fatal(err)
			}
			if tc.cloudEnd {
				h.auth.signedIn = true
				h.auth.setCloudHistory([]hg.CloudProgress{{Series: s9, EpisodeID: "s9-17", EpisodeIndex: 17,
					Position: dur, Duration: dur, EpisodeCount: 20, UpdatedAt: time.Now().Add(-time.Hour)}})
			}
			h.trackTab = tc.tab
			a.hgSelectRoot(hgRootTrack)
			h.trackRev++
			tt.Frame()
			goOn := func() *fakeHGVideoPlayer {
				t.Helper()
				hgClick(t, tt, "继续观看")
				waitUntil(t, a, tt, "episode 17", func() bool {
					return h.player != nil && h.player.series.ID == "s9" && h.player.epIdx == 16 && h.player.pl.vp != nil && !h.player.loading
				})
				return h.player.pl.vp.(*fakeHGVideoPlayer)
			}

			goOn().setPos(tc.left)
			for range 3 {
				tt.Frame()
			}
			a.hgPop()
			tt.Frame()
			vp := goOn()
			if at := vp.Position(); at != tc.want {
				t.Fatalf("left at %v, goes on from %v, want %v", tc.left, at, tc.want)
			}

			// It plays on there, not taken for ended, then to its end.
			hp := h.player
			for range 3 {
				a.hgTickAt(hp, hp.currentPos(), dur, time.Now())
			}
			if hp.finished || hp.epIdx != 16 {
				t.Fatal("resuming near the end ended the episode")
			}
			a.hgFinish(hp, dur, dur)
			if at := h.savedPosition("s9", eps("s9")[16]); at != 0 {
				t.Fatalf("played to its end, it goes on from %v", at)
			}
		})
	}
}
