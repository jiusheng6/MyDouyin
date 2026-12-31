package app

import (
	"path/filepath"
	"testing"
	"time"

	"douyin/internal/dy"
)

// #1747: what a chat no longer in the inbox left unread, as a group the user
// has left, goes from the badge, and stays gone in another mode, after signing
// out and in, and after a restart.
func TestDMLeftGroupLeavesBadge1747(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	start := func() *app {
		a, _ := dmTestApp(t)
		a.settingsFile = file
		t.Cleanup(a.flushDiskWriters)
		return a
	}
	a := start()
	now := a.clockNow()
	group := dy.Chat{ID: "g", Group: true}
	friend := dy.Chat{ID: "f"}
	pollTestDMs(t, a, group, friend)
	for i := range 84 {
		group.Msgs = append(group.Msgs, dy.Message{Text: "群消息", Time: now.Add(time.Duration(i) * time.Second)})
	}
	friend.Msgs = []dy.Message{{Text: "在吗", Time: now}}
	pollTestDMs(t, a, group, friend)
	if a.dmUnread() != 85 {
		t.Fatalf("before leaving: unread %d, want 85", a.dmUnread())
	}

	// Signed out, the group left on the phone, signed in again.
	a.resetAccount()
	a.syncDMWatch()
	if a.dmUnread() != 0 {
		t.Fatalf("signed out: unread %d", a.dmUnread())
	}
	a.signedIn, a.me.ID = true, "A"
	a.mode = modeBili // the inbox is watched there too
	pollTestDMs(t, a, friend)
	if a.dmUnread() != 1 {
		t.Fatalf("after leaving: unread %d, want the friend's 1", a.dmUnread())
	}
	a.mode = modeDouyin
	a.syncDMWatch()
	if a.dmUnread() != 1 {
		t.Fatalf("back in Douyin: unread %d, want 1", a.dmUnread())
	}

	a.stopDMWatch()
	a.flushDiskWriters()
	b := start()
	w := &dmWatch{}
	b.bindDMAccount(w, "A")
	if w.total != 1 {
		t.Fatalf("after a restart: total %d, unread %v", w.total, w.unread)
	}
}
