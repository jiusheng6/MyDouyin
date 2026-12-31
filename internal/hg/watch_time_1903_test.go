package hg

import (
	"path/filepath"
	"testing"
	"time"
)

// Watch time survives a restart; a new day starts today's over and keeps the total (#1903).
func TestWatchTimeAcrossRestartAndMidnight1903(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	now := time.Date(2026, 12, 31, 23, 50, 0, 0, time.Local)
	open := func() *HistoryStore {
		s, err := NewHistoryStore(path)
		if err != nil {
			t.Fatal(err)
		}
		s.now = func() time.Time { return now }
		return s
	}
	check := func(s *HistoryStore, today, total time.Duration) {
		t.Helper()
		if d, all := s.WatchTime(); d != today || all != total {
			t.Fatalf("today %v, total %v; want %v, %v", d, all, today, total)
		}
	}
	s := open()
	check(s, 0, 0)
	s.AddWatchTime(5 * time.Minute)
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	s = open()
	check(s, 5*time.Minute, 5*time.Minute)
	now = now.Add(20 * time.Minute)
	check(s, 0, 5*time.Minute)
	s.AddWatchTime(2 * time.Minute)
	check(s, 2*time.Minute, 7*time.Minute)
}
