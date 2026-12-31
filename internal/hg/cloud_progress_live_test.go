package hg

import (
	"context"
	"testing"
	"time"
)

// TestLiveCloudReadProgressReadOnly verifies the read-only progress list
// endpoint live. Skipped in -short mode; never writes progress.
func TestLiveCloudReadProgressReadOnly(t *testing.T) {
	if testing.Short() {
		t.Skip("live cloud progress read probe; run without -short")
	}
	c, err := New(Config{ProfileDir: t.TempDir(), Direct: true, PlaybackConfigURL: "-"})
	if err != nil {
		t.Fatal(err)
	}
	s := NewAccountService(c)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// Read-only call without a session cookie is rejected locally with
	// ErrNotLoggedIn by design (matches CloudHistory). Attach an explicit
	// session-free check through the anonymous transport to confirm upstream
	// still answers code=0 for a fresh guest's empty progress list.
	s.session = &accountSession{}
	page, err := s.CloudReadProgress(ctx, []int{2, 3, 4}, 20, nil)
	if err != nil {
		t.Fatalf("CloudReadProgress: %v", err)
	}
	t.Logf("cloud read progress OK: items=%d hasMore=%v", len(page.Items), page.HasMore)
}
