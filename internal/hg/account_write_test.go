package hg

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"testing"
)

func jsonNum(body map[string]any, key string) int {
	switch v := body[key].(type) {
	case json.Number:
		n, _ := strconv.Atoi(v.String())
		return n
	case float64:
		return int(v)
	}
	return -999
}

func TestPostEpisodeCommentUsesItemCommentEnums(t *testing.T) {
	s, f := signedIn(t)
	var gotBody map[string]any
	f.handle("/novel/commentapi/comment/add/v1/", func(w http.ResponseWriter, r *http.Request) {
		gotBody = readGzipJSON(t, r)
		if r.Header.Get("Comment-Source") != "4" || r.Header.Get("Server-Channel") != "18" {
			t.Errorf("headers Comment-Source=%q Server-Channel=%q", r.Header.Get("Comment-Source"), r.Header.Get("Server-Channel"))
		}
		if r.Header.Get("Cookie") != "sessionid=abc" || r.Header.Get("x-tt-token") != "tt" {
			t.Errorf("credentials missing")
		}
		writeJSON(w, map[string]any{
			"code": 0,
			"data": map[string]any{
				"comment_info": map[string]any{
					"comment_id": "9001",
					"common":     map[string]any{"content": map[string]any{"text": "好看"}, "create_timestamp": 1767000000},
				},
			},
		})
	})
	c, err := s.PostEpisodeComment(t.Context(), "7300000000000000001", "7400000000000000001", "  好看  ")
	if err != nil {
		t.Fatal(err)
	}
	if jsonNum(gotBody, "group_type") != ugcRelativeSeriesVideo || jsonNum(gotBody, "data_type") != ugcDataTypeNewItem ||
		jsonNum(gotBody, "comment_type") != ugcNovelUserComment || jsonNum(gotBody, "commit_source") != commitSourceItemAdd {
		t.Fatalf("body enums = %v", gotBody)
	}
	if gotBody["group_id"] != "7400000000000000001" {
		t.Fatalf("group_id = %v, want episodeID", gotBody["group_id"])
	}
	if bp := gotBody["business_param"].(map[string]any); bp["book_id"] != "7300000000000000001" {
		t.Fatalf("business_param.book_id = %v", bp)
	}
	if c.ID != "9001" || c.Text != "好看" {
		t.Fatalf("comment = %+v", c)
	}
}

func TestPostEpisodeCommentMinimalResponseFallsBack(t *testing.T) {
	s, f := signedIn(t)
	f.handle("/novel/commentapi/comment/add/v1/", func(w http.ResponseWriter, r *http.Request) {
		_ = readGzipJSON(t, r)
		writeJSON(w, map[string]any{"code": 0, "data": map[string]any{"comment_id": "9002"}})
	})
	c, err := s.PostEpisodeComment(t.Context(), "7300000000000000001", "7400000000000000001", "棒")
	if err != nil || c.ID != "9002" || c.Text != "棒" {
		t.Fatalf("c=%+v err=%v", c, err)
	}
}

// A comment 红果 gives no id for was not posted as far as anyone can tell.
func TestPostEpisodeCommentUnconfirmed(t *testing.T) {
	s, f := signedIn(t)
	f.handle("/novel/commentapi/comment/add/v1/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"code": 0, "data": map[string]any{}})
	})
	if c, err := s.PostEpisodeComment(t.Context(), "7300000000000000001", "7400000000000000001", "棒"); err == nil {
		t.Fatalf("no id passed for posted: %+v", c)
	}
}

func TestReplyEpisodeCommentPayload(t *testing.T) {
	s, f := signedIn(t)
	var bodies []map[string]any
	f.handle("/novel/commentapi/reply/add/v1/", func(w http.ResponseWriter, r *http.Request) {
		bodies = append(bodies, readGzipJSON(t, r))
		writeJSON(w, map[string]any{"code": 0, "data": map[string]any{"reply": map[string]any{
			"reply_id": "r1", "Common": map[string]any{"create_timestamp": 1798722394},
		}}})
	})
	c, err := s.ReplyEpisodeComment(t.Context(), "7300000000000000001", "7400000000000000001", "c1", "", "回复一")
	if err != nil || c.ID != "r1" || c.CreatedAt.Unix() != 1798722394 {
		t.Fatalf("reply = %+v, %v", c, err)
	}
	if _, err := s.ReplyEpisodeComment(t.Context(), "7300000000000000001", "7400000000000000001", "c1", "r0", "回复楼中楼"); err != nil {
		t.Fatal(err)
	}
	if len(bodies) != 2 {
		t.Fatalf("bodies = %d", len(bodies))
	}
	b0 := bodies[0]
	if b0["reply_to_comment_id"] != "c1" || jsonNum(b0, "commit_source") != commitSourceItemReply || jsonNum(b0, "group_type") != ugcRelativeSeriesVideo {
		t.Fatalf("top reply body = %v", b0)
	}
	if _, has := b0["reply_to_replyid"]; has {
		t.Fatalf("empty replyToReplyID must be omitted: %v", b0)
	}
	b1 := bodies[1]
	if b1["reply_to_replyid"] != "r0" || b1["parent_reply_id"] != "r0" {
		t.Fatalf("nested reply body = %v", b1)
	}
}

func TestLikeCommentByIDActionsAndLikeFlag(t *testing.T) {
	s, f := signedIn(t)
	var bodies []map[string]any
	f.handle("/novel/commentapi/comment/do_action/v1/", func(w http.ResponseWriter, r *http.Request) {
		bodies = append(bodies, readGzipJSON(t, r))
		writeJSON(w, map[string]any{"code": 0, "data": map[string]any{}})
	})
	if err := s.LikeCommentByID(t.Context(), "c100", "7400000000000000001", true); err != nil {
		t.Fatal(err)
	}
	if err := s.LikeCommentByID(t.Context(), "c100", "7400000000000000001", false); err != nil {
		t.Fatal(err)
	}
	if jsonNum(bodies[0], "action_type") != ugcActionAgree || jsonNum(bodies[1], "action_type") != ugcActionCancelAgree {
		t.Fatalf("action types = %v", bodies)
	}
	if jsonNum(bodies[0], "object_type") != ugcObjectTypeComment || bodies[0]["comment_id"] != "c100" {
		t.Fatalf("body = %v", bodies[0])
	}
}

func TestPostAndLikeSeriesReview(t *testing.T) {
	s, f := signedIn(t)
	var addBody, diggBody map[string]any
	f.handle("/novel/commentapi/comment/add/v1/", func(w http.ResponseWriter, r *http.Request) {
		addBody = readGzipJSON(t, r)
		writeJSON(w, map[string]any{"code": 0, "data": map[string]any{"comment_info": map[string]any{"comment_id": "sr1"}}})
	})
	f.handle("/reading/ugc/novel_comment/digg/v1/", func(w http.ResponseWriter, r *http.Request) {
		diggBody = readGzipJSON(t, r)
		writeJSON(w, map[string]any{"code": 0, "data": map[string]any{}})
	})
	c, err := s.PostSeriesReview(t.Context(), "7300000000000000001", 9, "节奏紧凑")
	if err != nil {
		t.Fatal(err)
	}
	// As 红果 took it for real; the score and data_type make it a review.
	param, _ := addBody["business_param"].(map[string]any)
	if jsonNum(param, "score") != 9 || param["book_id"] != "7300000000000000001" || jsonNum(addBody, "data_type") != 2 ||
		jsonNum(addBody, "group_type") != 1 || jsonNum(addBody, "commit_source") != 3 || addBody["group_id"] != "7300000000000000001" || addBody["text"] != "节奏紧凑" {
		t.Fatalf("review body = %v", addBody)
	}
	if c.ID != "sr1" || c.Score != "9" || c.Text != "节奏紧凑" {
		t.Fatalf("review comment = %+v", c)
	}
	if err := s.LikeSeriesReview(t.Context(), "7300000000000000001", "sr1", true); err != nil {
		t.Fatal(err)
	}
	if jsonNum(diggBody, "digg_type") != diggActionLike || jsonNum(diggBody, "target_type") != diggTargetTypeComment || diggBody["comment_id"] != "sr1" {
		t.Fatalf("digg body = %v", diggBody)
	}
	if err := s.LikeSeriesReview(t.Context(), "7300000000000000001", "sr1", false); err != nil {
		t.Fatal(err)
	}
	if jsonNum(diggBody, "digg_type") != diggActionUnlike {
		t.Fatalf("undigg body = %v", diggBody)
	}
}

func TestAccountWriteValidationAuthAndUpstreamError(t *testing.T) {
	s, _ := newTestAccount(t)
	if _, err := s.PostEpisodeComment(t.Context(), "7300000000000000001", "7400000000000000001", "x"); !errors.Is(err, ErrNotLoggedIn) {
		t.Fatalf("expected ErrNotLoggedIn, got %v", err)
	}
	s, f := signedIn(t)
	if _, err := s.PostEpisodeComment(t.Context(), "bad", "7400000000000000001", "x"); err == nil {
		t.Fatal("expected invalid series id error")
	}
	if _, err := s.PostEpisodeComment(t.Context(), "7300000000000000001", "7400000000000000001", "   "); err == nil {
		t.Fatal("expected empty text error")
	}
	if _, err := s.PostSeriesReview(t.Context(), "7300000000000000001", 11, "x"); err == nil {
		t.Fatal("expected invalid score error")
	}
	f.handle("/novel/commentapi/comment/do_action/v1/", func(w http.ResponseWriter, r *http.Request) {
		_ = readGzipJSON(t, r)
		writeJSON(w, map[string]any{"code": 103001, "message": "评论长度不正确"})
	})
	err := s.LikeCommentByID(t.Context(), "c100", "", true)
	var apiErr *AccountAPIError
	if !errors.As(err, &apiErr) || apiErr.Code != 103001 {
		t.Fatalf("upstream error = %v", err)
	}
}

func TestSetCloudFavoriteBookTypeUsesKnownContentType(t *testing.T) {
	s, f := signedIn(t)
	var sentTypes []int
	f.handle("/reading/bookapi/bookshelf/video/update/v1/", func(w http.ResponseWriter, r *http.Request) {
		b := readGzipJSON(t, r)
		list := b["update_bookshelf_video_list"].([]any)
		row := list[0].(map[string]any)
		v64, _ := row["book_type"].(json.Number).Int64()
		sentTypes = append(sentTypes, int(v64))
		writeJSON(w, map[string]any{"code": 0, "data": map[string]any{}})
	})
	f.handle("/reading/bookapi/bookshelf/video/info/v1/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"code": 0, "data": map[string]any{"book_list": []any{}, "books": []any{}}})
	})

	// nil client falls back to BookTypeSeries (2) without panicking.
	s.client = nil
	_, _ = s.SetCloudFavorite(t.Context(), "7300000000000000001", true)

	// Known PUGC and album ids get their own book types.
	s.client = &Client{contentTypes: map[string]int{
		"7300000000000000002": ContentTypePUGC,
		"7300000000000000003": ContentTypeAlbum,
	}}
	_, _ = s.SetCloudFavorite(t.Context(), "7300000000000000002", true)
	_, _ = s.SetCloudFavorite(t.Context(), "7300000000000000003", true)
	_, _ = s.SetCloudFavorite(t.Context(), "7300000000000000004", true) // unknown -> series 2

	if len(sentTypes) != 4 {
		t.Fatalf("sentTypes = %v", sentTypes)
	}
	if sentTypes[0] != BookTypeSeries || sentTypes[1] != BookTypeSingle || sentTypes[2] != BookTypeAlbum || sentTypes[3] != BookTypeSeries {
		t.Fatalf("book types sent = %v, want [2 4 3 2]", sentTypes)
	}
}
