package core

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"douyin/internal/dy"
	"douyin/internal/yt"
)

const (
	dyLike2017 = "/api/v1/modes/douyin/comments/like"
	ytLike2017 = "/api/v1/modes/youtube/comments/like"
)

// A phone's heart on a Douyin comment reaches Douyin, which likes a reply
// apart from a top-level comment (#2017).
func TestDouyinCommentLike2017(t *testing.T) {
	c := startCore(t, Config{})
	a, err := c.modeLocked(ModeDouyin)
	if err != nil {
		t.Fatal(err)
	}
	m, api := a.(*dyMode), &fakeDYAPI{}
	m.testAPI = api
	var refused struct{ Error Error }
	if code := call(t, c, "POST", dyLike2017, CommentLikeRequest{ID: "v1", CommentID: "c1", Like: true}, &refused); code != http.StatusUnauthorized || refused.Error.Code != "need_login" {
		t.Fatalf("signed out: HTTP %d %+v, want need_login", code, refused.Error)
	}
	signInTestDY(t, m.e.profileDir)
	var got map[string]bool
	if code := call(t, c, "POST", dyLike2017, CommentLikeRequest{ID: "v1", CommentID: "c1", Like: true}, &got); code != http.StatusOK || !got["liked"] {
		t.Fatalf("like: HTTP %d %v", code, got)
	}
	call(t, c, "POST", dyLike2017, CommentLikeRequest{ID: "v1", CommentID: "r1", Reply: true}, &got)
	if want := []string{"v1 c1 reply=false on=true", "v1 r1 reply=true on=false"}; !slices.Equal(api.commentLikes, want) {
		t.Fatalf("sent %q, want %q", api.commentLikes, want)
	}
	api.commentLikeErr = dy.ErrNeedLogin
	if code := call(t, c, "POST", dyLike2017, CommentLikeRequest{ID: "v1", CommentID: "c1", Like: true}, &refused); code != http.StatusUnauthorized {
		t.Fatalf("Douyin refused, the phone was told HTTP %d", code)
	}
}

func TestTikTokCommentLike2017(t *testing.T) {
	api := &fakeTTAPI{}
	m := newTestTTMode(t, api)
	if err := m.LikeComment(t.Context(), CommentLikeRequest{ID: "v1", CommentID: "r1", Reply: true, Like: true}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"v1 r1 reply=true on=true"}; !slices.Equal(api.commentLikes, want) {
		t.Fatalf("sent %q, want %q", api.commentLikes, want)
	}
}

type likingYT struct {
	fakeYT
	web  bool // signed in on the web, whose comments can be liked
	sent []string
}

func (f *likingYT) HasSession() bool { return true }
func (f *likingYT) Comments(_ context.Context, token string) (yt.CommentPage, error) {
	c := yt.Comment{ID: "c1", Text: "hi", ReplyToken: "replies"}
	if token == "replies" {
		c = yt.Comment{ID: "r1", Text: "yes"}
	}
	if f.web {
		c.Liked, c.LikeAction, c.UnlikeAction = true, "like-"+c.ID, "unlike-"+c.ID
	}
	return yt.CommentPage{Items: []yt.Comment{c}}, nil
}
func (f *likingYT) LikeComment(_ context.Context, action string) error {
	f.sent = append(f.sent, action)
	return nil
}

// YouTube's comments offer the like only to its web sign-in: with the TV
// login the page says so and a phone shows no heart to press (#2017).
func TestYouTubeCommentLike2017(t *testing.T) {
	for _, web := range []bool{true, false} {
		fake := &likingYT{web: web}
		swap(t, &newYTService, func(yt.Config) yt.Service { return fake })
		c := startCore(t, Config{})
		var page, replies CommentPage
		call(t, c, "GET", "/api/v1/modes/youtube/comments?id=v1", nil, &page)
		call(t, c, "GET", "/api/v1/modes/youtube/comments?id=v1&replyId=c1", nil, &replies)
		if page.CanLike != web || replies.CanLike != web || len(page.Items) != 1 || page.Items[0].Liked != web {
			t.Fatalf("web=%v: page %+v, replies %+v", web, page, replies)
		}
		if !web {
			continue
		}
		var got map[string]bool
		call(t, c, "POST", ytLike2017, CommentLikeRequest{ID: "v1", CommentID: "c1"}, &got)
		c.Trim(40) // the app goes to the background with the comments on screen
		call(t, c, "POST", ytLike2017, CommentLikeRequest{ID: "v1", CommentID: "r1", Reply: true, Like: true}, &got)
		if want := []string{"unlike-c1", "like-r1"}; !slices.Equal(fake.sent, want) {
			t.Fatalf("sent %q, want %q", fake.sent, want)
		}
	}
}
