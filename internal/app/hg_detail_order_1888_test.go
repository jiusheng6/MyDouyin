package app

import (
	"context"
	"fmt"
	"testing"

	"douyin/internal/hg"
)

// #1888: a drama's page lists 相关推荐 above 剧评, whose pages load without end
// as one scrolls down.
func TestHGDetailRecommendsAboveReviews1888(t *testing.T) {
	t.Parallel()
	s := hg.Series{ID: "s1", Title: "谁让这个文盲修仙的第九季", EpisodeCount: 12, Score: "9.2",
		Abstract: "一个不识字的少年误入仙门，靠一本谁也看不懂的旧书走上修仙路。"}
	svc := &playerStubHGService{stubHGService: stubHGService{
		getSeriesFn: func(context.Context, string) (hg.Series, error) { return s, nil },
		episodesFn: func(context.Context, string) ([]hg.Episode, error) {
			eps := make([]hg.Episode, 12)
			for i := range eps {
				eps[i] = hg.Episode{ID: fmt.Sprintf("e%d", i+1), Index: i + 1}
			}
			return eps, nil
		},
		recommendFn: func(context.Context, string) ([]hg.Series, error) {
			recs := make([]hg.Series, 8)
			for i := range recs {
				recs[i] = hg.Series{ID: fmt.Sprintf("r%d", i), Title: fmt.Sprintf("推荐短剧%d", i+1), EpisodeCount: 60}
			}
			return recs, nil
		},
		seriesCommentsFn: func(_ context.Context, _, cursor string) (hg.CommentPage, error) {
			var page hg.CommentPage
			for i := range 20 {
				page.Items = append(page.Items, hg.Comment{ID: fmt.Sprintf("%s-%d", cursor, i), Author: fmt.Sprintf("观众%d", i+1), Text: "节奏很快，一口气看完了"})
			}
			page.HasMore, page.Cursor = true, cursor+"n"
			return page, nil
		},
	}}
	a, _, _, _ := newHGPlayerTestEnv(t, svc, 0)
	tt := newTesterSized(a, 1280, 1000)
	a.switchMode(modeHongguo)
	tt.Frame()
	a.hgOpenDetail(s)
	waitUntil(t, a, tt, "the page", func() bool { return tt.HasText("推荐短剧1") && tt.HasText("观众1") })
	saveShot(t, tt, "1888-detail")
	eps, _ := tt.Find("选集")
	recs, ok := tt.Find("相关推荐")
	reviews, ok2 := tt.Find("剧评")
	if !ok || !ok2 || !(eps.Y < recs.Y && recs.Y < reviews.Y) {
		t.Fatalf("选集 at %v, 相关推荐 at %v, 剧评 at %v, want them in that order", eps.Y, recs.Y, reviews.Y)
	}
}
