package yt

import (
	"encoding/json"
	"testing"
)

// The count comes from whichever place YouTube puts it: the comments header's
// full one first, then its rounded one or the comments panel's title, and
// before any comments load, the watch page's own comments panel (#1863). The
// panel's shape is a watch page's of 2026-12-31.
func TestCommentCountPlaces(t *testing.T) {
	const panel = `"engagementPanelTitleHeaderRenderer":{"title":{"runs":[{"text":"评论"}]},"contextualInfo":{"runs":[{"text":"246万"}]}}`
	doc := func(s string) map[string]any {
		var m map[string]any
		if err := json.Unmarshal([]byte(s), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	for _, tc := range []struct{ body, want string }{
		{`{"a":[{"commentsHeaderRenderer":{"countText":{"runs":[{"text":"2,464,522"},{"text":" 条评论"}]},"commentsCount":{"runs":[{"text":"246万"}]}}},{` + panel + `}]}`, "2,464,522 条评论"},
		{`{"a":[{"commentsHeaderRenderer":{"commentsCount":{"runs":[{"text":"246万"}]}}}]}`, "246万"},
		{`{"a":[{` + panel + `}]}`, "246万"},
	} {
		if got := parseCommentsResponse(doc(tc.body)).TotalText; got != tc.want {
			t.Errorf("%s: total %q, want %q", tc.body, got, tc.want)
		}
	}
	var d VideoDetail
	parseWatchInitialData(doc(`{"engagementPanels":[
		{"engagementPanelSectionListRenderer":{"panelIdentifier":"engagement-panel-comments-section","header":{`+panel+`}}},
		{"engagementPanelSectionListRenderer":{"panelIdentifier":"engagement-panel-ads","header":{"engagementPanelTitleHeaderRenderer":{"contextualInfo":{"runs":[{"text":"3"}]}}}}}]}`), &d)
	if d.CommentsText != "246万" {
		t.Errorf("the watch page says %q", d.CommentsText)
	}
}
