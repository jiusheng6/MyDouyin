package core

import (
	"reflect"
	"strings"
	"testing"

	"douyin/internal/dy"
)

// #1977: an author's page tells the phone which runs of the signature are an
// @某人 and whose page each opens; a signature naming nobody has no runs.
func TestDouyinAuthorSignatureSegments1977(t *testing.T) {
	t.Parallel()
	sig := "🍊恩师@小臭鱼香rose（恩师SHUE） 恋人@不可思议达尔文"
	span := func(s, id string) dy.Mention {
		i := strings.Index(sig, s)
		return dy.Mention{Start: i, End: i + len(s), SecUID: id}
	}
	api := &fakeDYAPI{
		profiles: map[string]dy.User{
			"sec-u1": {ID: "sec-u1", Name: "林", Signature: sig,
				SignatureMentions: []dy.Mention{span("@不可思议达尔文", "s2"), span("@小臭鱼香rose（恩师SHUE）", "s1")}},
			"sec-u2": {ID: "sec-u2", Name: "无", Signature: "没有提到谁"},
		},
		postPages: map[string][][]dy.Video{"sec-u1": {makeDYVideos("p", 1, 2)}, "sec-u2": {makeDYVideos("q", 1, 2)}},
	}
	m := newTestDYMode(t, api, true)
	page, err := m.Feed(t.Context(), FeedQuery{Channel: "author:sec-u1"})
	if err != nil {
		t.Fatal(err)
	}
	want := []CommentSegment{
		{Kind: "text", Text: "🍊恩师"},
		{Kind: "mention", Text: "@小臭鱼香rose（恩师SHUE）", AuthorID: "s1"},
		{Kind: "text", Text: " 恋人"},
		{Kind: "mention", Text: "@不可思议达尔文", AuthorID: "s2"},
	}
	if got := page.Hero.Extra["signatureSegments"]; !reflect.DeepEqual(got, want) {
		t.Fatalf("segments = %+v, want %+v", got, want)
	}
	page, err = m.Feed(t.Context(), FeedQuery{Channel: "author:sec-u2"})
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := page.Hero.Extra["signatureSegments"]; ok {
		t.Fatalf("a signature naming nobody has segments %+v", got)
	}
}
