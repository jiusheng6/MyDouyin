package app

import (
	"testing"
	"time"

	"douyin/internal/hg"
)

// #1653: the account has 1:20 of 凡人百世书's 1:22 episode, without its length,
// and the episode was left at 1:06 since. 继续观看 goes on from 1:06, and the
// account takes that place too.
func TestHGResumesPastAnAccountEndWithoutItsLength1653(t *testing.T) {
	t.Parallel()
	ep := hgEpisodes1473()[20]
	a, resume, _ := hgResumeEnv(t, []hg.CloudProgress{{Series: hg.Series{ID: "s8"}, EpisodeID: ep.ID, EpisodeIndex: 21,
		Position: 80 * time.Second, EpisodeCount: 112, UpdatedAt: time.Now().Add(-time.Hour)}})
	for range 2 { // and again from where that left off
		if at := resume().Position(); at != 66*time.Second {
			t.Fatalf("goes on from %v, want 1m6s", at)
		}
		a.hgStopPlayer()
	}
	left := hg.CloudProgress{Series: hg.Series{ID: "s8"}, EpisodeID: ep.ID, EpisodeIndex: 21, Position: 66 * time.Second, Duration: hgDur1473, UpdatedAt: time.Now()}
	if hgBehindAccount(a.hg, left) {
		t.Fatal("the place left at is not sent to the account")
	}
}
