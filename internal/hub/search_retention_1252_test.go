package hub

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestSearchRetentionDurationAndLargeHistory1252(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hub.json")
	l, err := OpenLog(path)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	now := base
	l.now = func() time.Time { return now }

	if got := l.SearchRetentionDays(); got != DefaultSearchRetentionDays {
		t.Fatalf("default retention = %d, want %d", got, DefaultSearchRetentionDays)
	}

	// Recording more than 60 searches keeps all recent searches on disk while
	// Searches(0) still honors the default 60-item dropdown cap.
	for i := range 95 {
		now = base.Add(time.Duration(i) * time.Minute)
		l.RecordSearch(fmt.Sprintf("query-%03d", i), Douyin)
	}
	if got := l.SearchCount(); got != 95 {
		t.Fatalf("SearchCount = %d, want 95", got)
	}
	if got := len(l.Searches(0)); got != maxSearches {
		t.Fatalf("Searches(0) = %d, want %d", got, maxSearches)
	}
	if got := len(l.Searches(200)); got != 95 {
		t.Fatalf("Searches(200) = %d, want 95", got)
	}

	// Flush and reopen preserves all 95 entries.
	if err := l.Flush(); err != nil {
		t.Fatal(err)
	}
	reloaded, err := OpenLog(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.SearchCount(); got != 95 {
		t.Fatalf("reloaded SearchCount = %d, want 95", got)
	}
}

func TestSearchRetentionPrunesExpiredAndUnlimitedKeepsAll1252(t *testing.T) {
	l, err := OpenLog("")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	l.now = func() time.Time { return now }

	// Seed entries across multiple ages using unlimited retention first.
	l.SetSearchRetentionDays(SearchRetentionUnlimited)
	ages := []struct {
		text string
		days int
	}{
		{"today", 0},
		{"two-weeks", 14},
		{"two-months", 60},
		{"half-year", 200},
		{"two-years", 730},
	}
	for _, a := range ages {
		l.now = func() time.Time { return now.AddDate(0, 0, -a.days) }
		l.RecordSearch(a.text, Douyin)
	}
	l.now = func() time.Time { return now }

	if got := l.SearchCount(); got != 5 {
		t.Fatalf("unlimited SearchCount = %d, want 5", got)
	}

	// Switching to 1 year removes only the 2-year-old record.
	if removed := l.SetSearchRetentionDays(365); removed != 1 {
		t.Fatalf("SetSearchRetentionDays(365) removed = %d, want 1", removed)
	}
	if got := l.SearchCount(); got != 4 {
		t.Fatalf("after 1-year retention SearchCount = %d, want 4", got)
	}

	// Switching to 30 days removes 60d and 200d records, keeping today and 14d.
	if removed := l.SetSearchRetentionDays(30); removed != 2 {
		t.Fatalf("SetSearchRetentionDays(30) removed = %d, want 2", removed)
	}
	got := l.Searches(10)
	if len(got) != 2 || got[0].Text != "today" || got[1].Text != "two-weeks" {
		t.Fatalf("remaining after 30d = %+v", got)
	}
}

func TestForgetSearchesOlderThanPersists1252(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hub.json")
	l, err := OpenLog(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	l.SetSearchRetentionDays(SearchRetentionUnlimited)
	for _, item := range []struct {
		text string
		src  Source
		days int
	}{
		{"recent", Douyin, 3},
		{"month-old", Bili, 40},
		{"year-old", Hongguo, 400},
	} {
		l.now = func() time.Time { return now.AddDate(0, 0, -item.days) }
		l.RecordSearch(item.text, item.src)
	}
	l.now = func() time.Time { return now }

	if removed := l.ForgetSearchesOlderThan(now.AddDate(0, 0, -30)); removed != 2 {
		t.Fatalf("ForgetSearchesOlderThan(30d) removed = %d, want 2", removed)
	}
	if err := l.Flush(); err != nil {
		t.Fatal(err)
	}

	reloaded, err := OpenLog(path)
	if err != nil {
		t.Fatal(err)
	}
	got := reloaded.Searches(10)
	if len(got) != 1 || got[0].Text != "recent" {
		t.Fatalf("reloaded after prune = %+v, want [recent]", got)
	}
}
