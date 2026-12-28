package app

import (
	"testing"
	"time"

	"douyin/internal/bili"
)

// 屏蔽管理's rules go along in an exported settings file, joining those of the
// computer that imports it, and signing in brings the account's own blacklist
// (#1678).
func TestBiliBlacklistReachesAnotherComputer1678(t *testing.T) {
	t.Parallel()
	from := settingsApp(t, `{}`)
	from.biliBlockAuthor(303, "吵闹UP", false)
	from.biliMuteTopic("单机游戏", "BV1game")
	data, err := from.settingsBackupJSON(time.Now())
	if err != nil {
		t.Fatal(err)
	}

	svc := &stubBiliService{loggedIn: true, blocked: []bili.Author{{MID: 303, Name: "吵闹UP"}, {MID: 505, Name: "手机上拉黑的"}}}
	to, tt, _ := newBiliTestApp(t, svc)
	to.switchMode(modeBili)
	to.biliBlockAuthor(404, "这里拉黑的", false)
	if _, err := to.restoreSettings(data); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, to, tt, "the account's blacklist", func() bool { return to.bili.filter.blockedMIDs[505] })
	f := to.bili.filter
	if len(f.BlockedAuthors) != 3 || !f.blockedMIDs[303] || !f.blockedMIDs[404] || !f.isTopicMuted("单机游戏") || !f.dislikedBVIDs["BV1game"] {
		t.Fatalf("rules after the import: %+v", f)
	}
}
