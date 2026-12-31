package core

import (
	"errors"
	"slices"
	"testing"

	"douyin/internal/dy"
)

// #1713: Douyin hears of a video once it was watched, as from the desktop: not
// of one swiped past, and once a play however many reports the player sends.
func TestDouyinTellsOnlyWhatWasWatchedAndOnce(t *testing.T) {
	api := &fakeDYAPI{}
	m := newTestDYMode(t, api, true)
	for _, id := range []string{"passed", "seen", "short"} {
		m.videos.put(id, dy.Video{ID: id})
	}
	report := func(session, id string, at int, finished bool) {
		_ = m.Report(t.Context(), ProgressReport{Source: ModeDouyin, SessionID: session, ID: id, PositionSec: at, Finished: finished})
	}
	report("s1", "passed", 1, false)
	report("s2", "seen", 15, false)
	report("s2", "seen", 30, false)
	report("s2", "seen", 31, true)
	report("s3", "short", 1, true)
	api.watchedErr = errors.New("page not ready")
	report("s4", "seen", 15, false)
	api.watchedErr = nil
	report("s4", "seen", 30, false)
	if want := []string{"seen", "short", "seen", "seen"}; !slices.Equal(api.watched, want) {
		t.Fatalf("told %v, want %v", api.watched, want)
	}
}
