package twitch

import (
	"testing"
	"time"
)

func TestIRCIdentity(t *testing.T) {
	line, ok := parseIRC("@badges=moderator/1,subscriber/8;display-name=tester :user!u@test PRIVMSG #chan :hi")
	m, valid := line.chatMessage(time.Now())
	if !ok || !valid || m.Author == nil || m.Author.Avatar != "" || len(m.Author.Badges) != 2 || m.Author.Badges[0].Label != "房管" {
		t.Fatalf("author %+v", m.Author)
	}
}
