package core

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"douyin/internal/tvbox"
)

// A film plugin's work skips the intro and outro set for it in every episode,
// kept in the file the desktop reads (#1745).
func TestPluginSkipRule(t *testing.T) {
	c := startCore(t, Config{})
	registerFakeDongpian(t, c, fakeCDN(t).URL)
	play := func(id string, ep int) PlaySession {
		t.Helper()
		s, _ := playAndFetch(t, c, PlayRequest{Source: ModeDongpian, ID: id, EpisodeIndex: ep})
		return s
	}
	if s := play("av_fanren_s1", 0); !s.CanSetSkip || s.SkipIntroSec != 0 || s.SkipOutroSec != 0 {
		t.Fatalf("before a rule: %+v", s)
	}
	set := func(rule SkipRule) {
		t.Helper()
		if st := call(t, c, "POST", "/api/v1/modes/dongpian/skip", rule, nil); st != http.StatusOK {
			t.Fatalf("skip HTTP %d", st)
		}
	}
	set(SkipRule{ID: "av_fanren_s1", IntroSec: 90, OutroSec: 60})
	if s := play("av_fanren_s1", 1); s.CurrentEpisodeIndex != 1 || s.SkipIntroSec != 90 || s.SkipOutroSec != 60 {
		t.Fatalf("another episode: %+v", s)
	}
	file := filepath.Join(c.env.profileDir, "drama-skip", fmt.Sprintf("%x.json", sha256.Sum256([]byte("plugin:dongpian\x00av_fanren_s1"))))
	var kept tvbox.SkipRule
	if b, err := os.ReadFile(file); err != nil || json.Unmarshal(b, &kept) != nil || kept != (tvbox.SkipRule{IntroSec: 90, OutroSec: 60}) {
		t.Fatalf("the desktop's file: %+v, %v", kept, err)
	}
	set(SkipRule{ID: "av_fanren_s1"})
	if s := play("av_fanren_s1", 0); s.SkipIntroSec != 0 || s.SkipOutroSec != 0 {
		t.Fatalf("after clearing: %+v", s)
	}

	// The short drama feed's clips and what is no film have none to set.
	var feed FeedPage
	call(t, c, "GET", "/api/v1/modes/dongpian/feed?channel=short", nil, &feed)
	clip, _ := playAndFetch(t, c, PlayRequest{Source: ModeDongpian, ID: feed.Items[0].ID, Extra: feed.Items[0].Extra})
	if clip.CanSetSkip {
		t.Fatalf("a clip: %+v", clip)
	}
	if st := call(t, c, "POST", "/api/v1/modes/weread/skip", SkipRule{ID: "book1", IntroSec: 90}, nil); st != http.StatusNotImplemented {
		t.Fatalf("a book's skip: HTTP %d", st)
	}
}
