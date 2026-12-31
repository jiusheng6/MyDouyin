package core

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"douyin/internal/hg"
)

// hgWriteAccount implements hgAccount plus the cross-agent write methods via
// optional method sets; everything is recorded in memory, never sent online.
type hgWriteAccount struct {
	hgAccount
	mu       sync.Mutex
	signedIn bool

	posts   []string // series|episode|text
	replies []string // series|episode|comment|replyToReply|text
	likes   []string // comment|group|like
	reviews []string // series|score|text
	revLike []string // series|comment|like
	dms     []string // series|episode|ms|text
	reserve []string

	err error
}

func (a *hgWriteAccount) LoggedIn() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.signedIn
}

func (a *hgWriteAccount) CurrentAccount() hg.Account { return hg.Account{Name: "测试账号"} }

func (a *hgWriteAccount) PostEpisodeComment(_ context.Context, seriesID, episodeID, text string) (hg.Comment, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.posts = append(a.posts, strings.Join([]string{seriesID, episodeID, text}, "|"))
	if a.err != nil {
		return hg.Comment{}, a.err
	}
	return hg.Comment{ID: "posted-1", Author: "测试账号", Text: text, CreatedAt: time.Now()}, nil
}

func (a *hgWriteAccount) ReplyEpisodeComment(_ context.Context, seriesID, episodeID, commentID, replyToReplyID, text string) (hg.Comment, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.replies = append(a.replies, strings.Join([]string{seriesID, episodeID, commentID, replyToReplyID, text}, "|"))
	if a.err != nil {
		return hg.Comment{}, a.err
	}
	return hg.Comment{ID: "reply-1", Author: "测试账号", Text: text, ReplyTo: "楼主"}, nil
}

func (a *hgWriteAccount) LikeCommentByID(_ context.Context, commentID, groupID string, like bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.likes = append(a.likes, strings.Join([]string{commentID, groupID, strconv.FormatBool(like)}, "|"))
	return a.err
}

func (a *hgWriteAccount) PostSeriesReview(_ context.Context, seriesID string, score int, text string) (hg.Comment, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.reviews = append(a.reviews, strings.Join([]string{seriesID, strconv.Itoa(score), text}, "|"))
	if a.err != nil {
		return hg.Comment{}, a.err
	}
	return hg.Comment{ID: "rev-1", Author: "测试账号", Text: text, Score: strconv.Itoa(score)}, nil
}

func (a *hgWriteAccount) LikeSeriesReview(_ context.Context, seriesID, commentID string, like bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.revLike = append(a.revLike, strings.Join([]string{seriesID, commentID, strconv.FormatBool(like)}, "|"))
	return a.err
}

func (a *hgWriteAccount) SendDanmaku(_ context.Context, seriesID, episodeID string, at time.Duration, text string) (hg.Danmaku, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.dms = append(a.dms, strings.Join([]string{seriesID, episodeID, strconv.FormatInt(at.Milliseconds(), 10), text}, "|"))
	if a.err != nil {
		return hg.Danmaku{}, a.err
	}
	return hg.Danmaku{ID: "dm-new", At: at, Text: text, CreatedAt: time.Now()}, nil
}

func (a *hgWriteAccount) CloudReserve(_ context.Context, seriesID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.reserve = append(a.reserve, seriesID)
	return a.err
}

type hgBareAccount struct {
	hgAccount
	signedIn bool
}

func (a *hgBareAccount) LoggedIn() bool { return a.signedIn }

type hgWriteCommentService struct {
	*fakeHG
}

func (hgWriteCommentService) ListEpisodeComments(_ context.Context, seriesID, epID, _ string) (hg.CommentPage, error) {
	return hg.CommentPage{Items: []hg.Comment{{ID: "c0", Text: seriesID + ":" + epID + " 评论"}}, Total: 1}, nil
}
func (hgWriteCommentService) ListSeriesComments(_ context.Context, seriesID, _ string) (hg.CommentPage, error) {
	return hg.CommentPage{Items: []hg.Comment{{ID: "sr0", Text: seriesID + " 剧评", Score: "9"}}}, nil
}

func TestHongguoCommentWritesAndDanmakuRoutes(t *testing.T) {
	acct := &hgWriteAccount{}
	swap(t, &newHGService, func(hg.Config) (hg.Service, error) { return &hgWriteCommentService{&fakeHG{}}, nil })
	swap(t, &newHGAccount, func(hg.Service, string) hgAccount { return acct })
	c := startCore(t, Config{})

	type errEnvelope struct {
		Error *Error `json:"error"`
	}

	// 1. Signed-out writes all return 401 need_login with ActionLogin, and never call upstream.
	signedOutCases := []struct {
		path string
		body any
	}{
		{"/api/v1/modes/hongguo/comments", CommentPostRequest{ID: "7001:8001", Text: "好看"}},
		{"/api/v1/modes/hongguo/comments/like", CommentLikeRequest{ID: "7001:8001", CommentID: "c1", Like: true}},
		{"/api/v1/hongguo/danmaku", map[string]any{"seriesId": "7001", "episodeId": "8001", "timeMs": 1500, "text": "名场面"}},
		{"/api/v1/hongguo/reviews", map[string]any{"seriesId": "7001", "score": 9, "text": "好看"}},
		{"/api/v1/hongguo/reviews/like", map[string]any{"seriesId": "7001", "commentId": "sr1", "like": true}},
		{"/api/v1/hongguo/reservations", map[string]any{"seriesId": "7001"}},
	}
	for _, tc := range signedOutCases {
		var env errEnvelope
		if code := call(t, c, "POST", tc.path, tc.body, &env); code != http.StatusUnauthorized ||
			env.Error == nil || env.Error.Code != "need_login" || env.Error.Action != ActionLogin {
			t.Fatalf("signed-out %s = HTTP %d, %+v", tc.path, code, env)
		}
	}
	if len(acct.posts)+len(acct.likes)+len(acct.dms)+len(acct.reviews)+len(acct.revLike)+len(acct.reserve) != 0 {
		t.Fatalf("upstream write called while signed out")
	}

	// 2. Comments listing still works and offers CanPost; existing GET danmaku route intact.
	var cp CommentPage
	if code := call(t, c, "GET", "/api/v1/modes/hongguo/comments?id=7001:8001", nil, &cp); code != http.StatusOK || !cp.CanPost || len(cp.Items) != 1 {
		t.Fatalf("comments GET = HTTP %d, %+v", code, cp)
	}
	var dmPage danmakuPage
	if code := call(t, c, "GET", "/api/v1/danmaku?source=hongguo&id=s1&ep=0&seg=0", nil, &dmPage); code != http.StatusOK || len(dmPage.Items) != 1 {
		t.Fatalf("GET danmaku route broken = HTTP %d, %+v", code, dmPage)
	}

	// 3. Sign in and exercise episode comment + replies.
	acct.mu.Lock()
	acct.signedIn = true
	acct.mu.Unlock()

	var posted Comment
	if code := call(t, c, "POST", "/api/v1/modes/hongguo/comments", CommentPostRequest{ID: "7001:8001", Text: "  这集反转绝了  "}, &posted); code != http.StatusOK ||
		posted.ID != "posted-1" || posted.Text != "这集反转绝了" {
		t.Fatalf("post comment = HTTP %d, %+v", code, posted)
	}
	call(t, c, "POST", "/api/v1/modes/hongguo/comments", CommentPostRequest{ID: "7001:8001", Text: "回楼主", ReplyID: "c0"}, &posted)
	call(t, c, "POST", "/api/v1/modes/hongguo/comments", CommentPostRequest{ID: "7001:8001", Text: "回楼中楼", ReplyID: "c0", ReplyToReplyID: "r9"}, &posted)
	if len(acct.posts) != 1 || acct.posts[0] != "7001|8001|这集反转绝了" {
		t.Fatalf("PostEpisodeComment args = %v", acct.posts)
	}
	if len(acct.replies) != 2 || acct.replies[0] != "7001|8001|c0||回楼主" || acct.replies[1] != "7001|8001|c0|r9|回楼中楼" {
		t.Fatalf("ReplyEpisodeComment args = %v", acct.replies)
	}

	// Bare seriesID is the review thread: generic PostComment refuses without score, never guesses.
	var badPost errEnvelope
	if code := call(t, c, "POST", "/api/v1/modes/hongguo/comments", CommentPostRequest{ID: "7001", Text: "无评分剧评"}, &badPost); code != http.StatusNotImplemented {
		t.Fatalf("bare series PostComment HTTP %d, want 501", code)
	}
	// Bad input 400.
	if code := call(t, c, "POST", "/api/v1/modes/hongguo/comments", CommentPostRequest{ID: "7001:8001", Text: "   "}, &badPost); code != http.StatusBadRequest {
		t.Fatalf("empty comment text HTTP %d", code)
	}

	// 4. LikeComment mapping: episode thread -> group_id episodeID; review thread -> LikeSeriesReview.
	var likeRes map[string]bool
	if code := call(t, c, "POST", "/api/v1/modes/hongguo/comments/like", CommentLikeRequest{ID: "7001:8001", CommentID: "c0", Like: true}, &likeRes); code != http.StatusOK || !likeRes["liked"] {
		t.Fatalf("like comment = HTTP %v, %v", code, likeRes)
	}
	call(t, c, "POST", "/api/v1/modes/hongguo/comments/like", CommentLikeRequest{ID: "7001", CommentID: "sr0", Like: false}, &likeRes)
	if len(acct.likes) != 1 || acct.likes[0] != "c0|8001|true" {
		t.Fatalf("LikeCommentByID args = %v", acct.likes)
	}
	if len(acct.revLike) != 1 || acct.revLike[0] != "7001|sr0|false" {
		t.Fatalf("generic review LikeSeriesReview args = %v", acct.revLike)
	}

	// 5. Review routes: post with score, like review, validation errors.
	var rev Comment
	if code := call(t, c, "POST", "/api/v1/hongguo/reviews", map[string]any{"seriesId": "7001", "score": 9, "text": "节奏很快"}, &rev); code != http.StatusOK ||
		rev.ID != "rev-1" || rev.Score != "9" || rev.Text != "节奏很快" {
		t.Fatalf("post review = HTTP %d, %+v", code, rev)
	}
	if len(acct.reviews) != 1 || acct.reviews[0] != "7001|9|节奏很快" {
		t.Fatalf("PostSeriesReview args = %v", acct.reviews)
	}
	for _, body := range []map[string]any{
		{"seriesId": "7001", "score": 0, "text": "评分零"},
		{"seriesId": "7001", "score": 11, "text": "超分"},
		{"seriesId": "", "score": 8, "text": "缺剧"},
		{"seriesId": "7001", "score": 8, "text": " "},
	} {
		if code := call(t, c, "POST", "/api/v1/hongguo/reviews", body, &badPost); code != http.StatusBadRequest {
			t.Fatalf("review validation %v -> HTTP %d", body, code)
		}
	}
	likeRes = nil
	if code := call(t, c, "POST", "/api/v1/hongguo/reviews/like", map[string]any{"seriesId": "7001", "commentId": "rev-9", "like": true}, &likeRes); code != http.StatusOK || !likeRes["liked"] {
		t.Fatalf("review like HTTP %d, %v", code, likeRes)
	}
	if len(acct.revLike) != 2 || acct.revLike[1] != "7001|rev-9|true" {
		t.Fatalf("review like args = %v", acct.revLike)
	}

	// 6. Danmaku route: success + 400 validation + server ErrNotLoggedIn mapped to 401.
	var dmResp struct {
		OK      bool `json:"ok"`
		Danmaku struct {
			ID      string  `json:"id"`
			TimeMs  int64   `json:"timeMs"`
			TimeSec float64 `json:"timeSec"`
			Text    string  `json:"text"`
		} `json:"danmaku"`
	}
	if code := call(t, c, "POST", "/api/v1/hongguo/danmaku", map[string]any{
		"seriesId": "7001", "episodeId": "8001", "timeMs": 12345, "text": "名场面",
	}, &dmResp); code != http.StatusOK || !dmResp.OK || dmResp.Danmaku.ID != "dm-new" || dmResp.Danmaku.TimeMs != 12345 || dmResp.Danmaku.Text != "名场面" {
		t.Fatalf("post danmaku = HTTP %d, %+v", code, dmResp)
	}
	if len(acct.dms) != 1 || acct.dms[0] != "7001|8001|12345|名场面" {
		t.Fatalf("SendDanmaku args = %v", acct.dms)
	}
	longText := strings.Repeat("字", hg.MaxDanmakuRunes+1)
	for _, body := range []map[string]any{
		{"seriesId": "7001", "episodeId": "8001", "timeMs": 1, "text": "  "},
		{"seriesId": "7001", "episodeId": "8001", "timeMs": 1, "text": longText},
		{"seriesId": "", "episodeId": "8001", "timeMs": 1, "text": "x"},
		{"seriesId": "7001", "episodeId": "", "timeMs": 1, "text": "x"},
		{"seriesId": "7001", "episodeId": "8001", "timeMs": -5, "text": "x"},
	} {
		if code := call(t, c, "POST", "/api/v1/hongguo/danmaku", body, &badPost); code != http.StatusBadRequest {
			t.Fatalf("danmaku validation -> HTTP %d, body %v", code, body)
		}
	}
	acct.err = hg.ErrNotLoggedIn
	if code := call(t, c, "POST", "/api/v1/hongguo/danmaku", map[string]any{
		"seriesId": "7001", "episodeId": "8001", "timeMs": 0, "text": "会话失效",
	}, &badPost); code != http.StatusUnauthorized || badPost.Error == nil || badPost.Error.Code != "need_login" {
		t.Fatalf("danmaku ErrNotLoggedIn mapping = HTTP %d, %+v", code, badPost)
	}
	acct.err = nil

	// 7. Create reservation route.
	var okRes map[string]bool
	if code := call(t, c, "POST", "/api/v1/hongguo/reservations", map[string]any{"seriesId": "reservation:9900"}, &okRes); code != http.StatusOK || !okRes["ok"] {
		t.Fatalf("create reservation = HTTP %d, %v", code, okRes)
	}
	if len(acct.reserve) != 1 || acct.reserve[0] != "9900" {
		t.Fatalf("CloudReserve args = %v", acct.reserve)
	}
}

// Accounts whose mocks do not implement the optional write methods get
// ErrUnsupported rather than a panic or a nil-call crash.
func TestHongguoWritesGracefulUnsupportedWithoutExtensionMethods(t *testing.T) {
	bare := &hgBareAccount{signedIn: true}
	h := &hongguoMode{acct: bare}
	ctx := t.Context()

	if _, err := h.PostComment(ctx, CommentPostRequest{ID: "1:2", Text: "hi"}); asError(err).Code != "unsupported" {
		t.Fatalf("PostComment unsupported = %v", err)
	}
	if err := h.LikeComment(ctx, CommentLikeRequest{ID: "1:2", CommentID: "c1", Like: true}); asError(err).Code != "unsupported" {
		t.Fatalf("LikeComment unsupported = %v", err)
	}
	if _, err := h.PostReview(ctx, "1", 8, "好"); asError(err).Code != "unsupported" {
		t.Fatalf("PostReview unsupported = %v", err)
	}
	if err := h.LikeReview(ctx, "1", "sr1", true); asError(err).Code != "unsupported" {
		t.Fatalf("LikeReview unsupported = %v", err)
	}
	if _, err := h.PostDanmaku(ctx, "1", "2", time.Second, "弹幕"); asError(err).Code != "unsupported" {
		t.Fatalf("PostDanmaku unsupported = %v", err)
	}
	if err := h.CreateReservation(ctx, "123"); asError(err).Code != "unsupported" {
		t.Fatalf("CreateReservation unsupported = %v", err)
	}

	// LikeComment fallback to LikeCommentByID when review liker missing and no colon in ID.
	likeOnly := &hgLikeOnlyAccount{}
	h2 := &hongguoMode{acct: likeOnly}
	if err := h2.LikeComment(ctx, CommentLikeRequest{ID: "500", CommentID: "c99", Like: true}); err != nil {
		t.Fatalf("LikeComment fallback err = %v", err)
	}
	if likeOnly.got != "c99|500|true" {
		t.Fatalf("LikeCommentByID fallback args = %q", likeOnly.got)
	}
	// CommentID empty compatibility uses req.ID when req.ID is a bare comment id.
	if err := h2.LikeComment(ctx, CommentLikeRequest{ID: "c100", Like: false}); err != nil || likeOnly.got != "c100|c100|false" {
		t.Fatalf("LikeComment req.ID fallback = %v, %q", err, likeOnly.got)
	}
}

type hgLikeOnlyAccount struct {
	hgAccount
	got string
}

func (*hgLikeOnlyAccount) LoggedIn() bool { return true }
func (a *hgLikeOnlyAccount) LikeCommentByID(_ context.Context, commentID, groupID string, like bool) error {
	a.got = strings.Join([]string{commentID, groupID, strconv.FormatBool(like)}, "|")
	return nil
}

type hgReviewListService struct {
	hg.Service
}

func (hgReviewListService) ListSeriesComments(_ context.Context, _, _ string) (hg.CommentPage, error) {
	return hg.CommentPage{Items: []hg.Comment{{ID: "sr1", Text: "剧评"}}}, nil
}

func (hgReviewListService) ListSeriesReplies(_ context.Context, _, _, _ string) (hg.CommentPage, error) {
	return hg.CommentPage{Items: []hg.Comment{{ID: "r1", Text: "回复"}}}, nil
}

func TestHongguoReviewThreadHidesPlainCompose(t *testing.T) {
	h := &hongguoMode{svc: hgReviewListService{}}
	cp, err := h.Comments(t.Context(), "7300000000000000001", "")
	if err != nil {
		t.Fatal(err)
	}
	if cp.CanPost {
		t.Fatal("review thread must not offer plain-text compose without score")
	}
	rp, err := h.CommentReplies(t.Context(), "7300000000000000001", "sr1", "")
	if err != nil {
		t.Fatal(err)
	}
	if rp.CanPost {
		t.Fatal("review reply thread must not offer plain-text compose")
	}
}
