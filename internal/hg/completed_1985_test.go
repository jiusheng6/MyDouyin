package hg

import (
	"path/filepath"
	"testing"
	"time"
)

// #1985: when the user said a series was watched stays through a restart and
// a backup, until they take it back or watch episodes that came since.
func TestCompletedAt1985(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "history.json")
	s, err := NewHistoryStore(path)
	if err != nil {
		t.Fatal(err)
	}
	last := func(n int) Episode { return Episode{ID: "e", Index: n, Duration: time.Minute} }
	drama := Series{ID: "d", Title: "文盲修仙", EpisodeCount: 3}
	at := time.Date(2027, 1, 1, 0, 0, 5, 0, time.Local)
	get := func(s *HistoryStore) WatchEntry { e, _ := s.Get("d"); return e }
	expect := func(what string, s *HistoryStore, want time.Time) {
		t.Helper()
		if got := get(s).Completed(); !got.Equal(want) {
			t.Fatalf("%s: completed at %v, want %v", what, got, want)
		}
	}

	_ = s.RecordProgress(drama, last(2), time.Minute)
	s.SetCompleted(get(s), at)
	expect("not watched through", s, time.Time{})
	_ = s.RecordProgress(drama, last(3), 30*time.Second)
	expect("watched, nothing said", s, time.Time{})
	before := get(s).UpdatedAt
	s.SetCompleted(get(s), at)
	if got := get(s).UpdatedAt; !got.Equal(before) {
		t.Error("saying so moved the series in 最近观看")
	}
	_ = s.RecordProgress(drama, last(3), time.Minute)
	_ = s.RecordProgress(drama, last(1), 0)
	expect("watching it again", s, at)
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	s, err = NewHistoryStore(path)
	if err != nil {
		t.Fatal(err)
	}
	expect("after a restart", s, at)

	data, err := s.ExportBackup()
	if err != nil {
		t.Fatal(err)
	}
	other, _ := NewHistoryStore("")
	_ = other.RecordProgress(drama, last(3), time.Minute)
	for range 2 {
		if _, err := other.ImportBackup(data); err != nil {
			t.Fatal(err)
		}
		expect("imported", other, at)
	}

	drama.EpisodeCount = 4
	_ = s.RecordProgress(drama, last(3), time.Minute)
	expect("an episode came since", s, time.Time{})
	_ = s.RecordProgress(drama, last(4), time.Minute)
	expect("and was watched", s, time.Time{})
	if _, err := s.ImportBackup(data); err != nil {
		t.Fatal(err)
	}
	expect("the time of fewer episodes imported", s, time.Time{})

	other.SetCompleted(get(other), time.Time{})
	expect("taken back", other, time.Time{})
	if !get(other).SeriesDone() {
		t.Error("taking the time back left the series unwatched")
	}

	// The account's record alone: this device keeps its own from then on.
	fresh, _ := NewHistoryStore("")
	fresh.SetCompleted(WatchEntry{SeriesID: "d", Title: "文盲修仙", EpisodeCount: 3, EpisodeIndex: 3, WatchedThrough: 3}, at)
	expect("the account's", fresh, at)
	if len(fresh.Recent()) != 1 {
		t.Error("the account's is not in 最近观看")
	}
}
