// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

package fq

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func newCommentTestService(t *testing.T, handler http.HandlerFunc) *Service {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	cfg := DefaultConfig(t.TempDir())
	cfg.DisableOHG = true
	cfg.AppAPIOrigin = srv.URL
	cfg.AppRegisterOrigin = srv.URL
	cfg.CommentAPIOrigin = srv.URL
	cfg.WebBaseURL = srv.URL
	cfg.HTTPClient = srv.Client()
	cfg.QPS = 200
	cfg.Burst = 200

	svc, err := NewService(cfg)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	t.Cleanup(func() { _ = svc.Close() })
	return svc
}

func TestBookCommentsHotLatestAndPagination(t *testing.T) {
	const bookID = "7143038691944959011"

	var mu sync.Mutex
	var gotSorts []int
	var gotCursors []string

	svc := newCommentTestService(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/service/2/device_register/":
			http.NotFound(w, r)
		case "/novel/commentapi/comment/list/" + bookID + "/v1/":
			if r.Header.Get("Comment-Source") != "1" || r.Header.Get("Server-Channel") != "34" {
				t.Errorf("unexpected headers: cs=%q sc=%q", r.Header.Get("Comment-Source"), r.Header.Get("Server-Channel"))
			}
			if r.Header.Get("x-gorgon") == "" || r.Header.Get("x-medusa") == "" {
				t.Errorf("missing fqsign headers on comment request")
			}
			raw, _ := io.ReadAll(r.Body)
			var req struct {
				Sort          int    `json:"sort"`
				GroupType     int    `json:"group_type"`
				CommentType   int    `json:"comment_type"`
				Cursor        string `json:"cursor"`
				BusinessParam struct {
					BookID string `json:"book_id"`
				} `json:"business_param"`
			}
			if err := json.Unmarshal(raw, &req); err != nil {
				t.Fatalf("unmarshal req: %v", err)
			}
			if req.GroupType != BookCommentGroupType || req.CommentType != BookCommentType || req.BusinessParam.BookID != bookID {
				t.Errorf("unexpected payload: %+v", req)
			}
			mu.Lock()
			gotSorts = append(gotSorts, req.Sort)
			gotCursors = append(gotCursors, req.Cursor)
			mu.Unlock()

			w.Header().Set("Content-Type", "application/json")
			if req.Sort == commentUpstreamSortTimeDesc {
				_, _ = w.Write([]byte(`{
					"code": 0,
					"data": {
						"common_list_info": {"cursor": "20", "has_more": true, "total": 88},
						"data_list": [{
							"comment": {
								"comment_id": "9000000000000000002",
								"common": {
									"status": 1,
									"group_id": "` + bookID + `",
									"create_timestamp": 1708066340,
									"content": {"text": "最新书评打卡"},
									"user_info": {"base_info": {"user_name": "最新读者"}, "user_tag": {"is_author": false}}
								},
								"expand": {"book_id": "` + bookID + `", "score": "8"},
								"stat": {"digg_count": 5, "reply_count": 0}
							}
						}]
					}
				}`))
				return
			}
			if req.Cursor == "" {
				_, _ = w.Write([]byte(`{
					"code": 0,
					"data": {
						"common_list_info": {
							"cursor": "{\"session_id\":\"sess_1\",\"offset\":20}",
							"has_more": true,
							"total": 443392
						},
						"extra": {
							"book_info": {"score": "9.8"},
							"score_cnt": 120500
						},
						"data_list": [{
							"comment": {
								"comment_id": "7336081969782539032",
								"common": {
									"status": 1,
									"group_id": "` + bookID + `",
									"create_timestamp": 1708066340,
									"content": {
										"text": "一环扣一环的神作！",
										"image_data_list": {
											"image_data": [{
												"web_url": "https://p3-reading-sign.fqnovelpic.com/full.jpeg",
												"web_uri": "https://p3-reading-sign.fqnovelpic.com/thumb.jpeg",
												"width": 800,
												"height": 600
											}]
										}
									},
									"user_info": {
										"base_info": {
											"user_id": "756908157844750",
											"user_name": "杀虫队队员",
											"user_avatar": "https://p3-reading-sign.fqnovelpic.com/avatar.jpeg"
										},
										"user_tag": {
											"is_author": true,
											"sticker": {"is_worn": true, "sticker": {"name": "吃瓜群众"}}
										}
									}
								},
								"expand": {
									"book_id": "` + bookID + `",
									"score": "10",
									"score_suffix_text": "观看56小时后点评"
								},
								"stat": {"digg_count": 691, "reply_count": 16},
								"user_action": {"author": 1, "is_author_stick": true, "user_digg": false}
							}
						}]
					}
				}`))
				return
			}
			// Page 2 returns same offset -> should clamp HasMore=false
			_, _ = w.Write([]byte(`{
				"code": 0,
				"data": {
					"common_list_info": {
						"cursor": "{\"session_id\":\"sess_1\",\"offset\":20}",
						"has_more": true,
						"total": 443392
					},
					"data_list": [{
						"comment": {
							"comment_id": "7336081969782539099",
							"common": {
								"status": 1,
								"group_id": "` + bookID + `",
								"create_timestamp": 1708066400,
								"content": {"text": "第二页书评"},
								"user_info": {"base_info": {"user_name": "书友乙"}}
							},
							"expand": {"book_id": "` + bookID + `"},
							"stat": {"digg_count": 12, "reply_count": 2}
						}
					}]
				}
			}`))
		default:
			http.NotFound(w, r)
		}
	})

	ctx := context.Background()
	p1, err := svc.BookComments(ctx, bookID, "", CommentSortHot)
	if err != nil {
		t.Fatalf("BookComments hot p1: %v", err)
	}
	if p1.Total != 443392 || p1.Score != "9.8" || p1.ScoreCount != 120500 || !p1.HasMore {
		t.Fatalf("unexpected page1 meta: %+v", p1)
	}
	if len(p1.Items) != 1 {
		t.Fatalf("items = %d, want 1", len(p1.Items))
	}
	got := p1.Items[0]
	if !got.IsAuthor || !got.AuthorPin || !got.AuthorDigg || got.UserBadge != "吃瓜群众" ||
		got.Score != "10" || got.ScoreSuffixText != "观看56小时后点评" ||
		got.Likes != 691 || got.ReplyCount != 16 || len(got.Images) != 1 {
		t.Fatalf("unexpected parsed comment: %+v", got)
	}

	p2, err := svc.BookComments(ctx, bookID, p1.Cursor, CommentSortHot)
	if err != nil {
		t.Fatalf("BookComments hot p2: %v", err)
	}
	if p2.HasMore || p2.Cursor != "" {
		t.Fatalf("expected non-advancing cursor to stop pagination, got HasMore=%v Cursor=%q", p2.HasMore, p2.Cursor)
	}

	latest, err := svc.BookComments(ctx, bookID, "", CommentSortLatest)
	if err != nil {
		t.Fatalf("BookComments latest: %v", err)
	}
	if len(latest.Items) != 1 || latest.Items[0].Text != "最新书评打卡" || latest.Cursor != "20" || !latest.HasMore {
		t.Fatalf("unexpected latest page: %+v", latest)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(gotSorts) != 3 || gotSorts[0] != 1 || gotSorts[1] != 1 || gotSorts[2] != 3 {
		t.Fatalf("upstream sort values = %v, want [1 1 3]", gotSorts)
	}
}

func TestParagraphCountsChapterCommentsRepliesAndLikes(t *testing.T) {
	const (
		bookID    = "7143038691944959011"
		itemID    = "7173216089122439711"
		commentID = "7270028228298801972"
	)

	// Verify XHTML paragraph index extraction skips empty <p> tags without shifting Fanqie idx attributes.
	markup := `<html><body><h1 idx="10000">第1章 空屋</h1><p idx="0"><blk>第一段</blk></p><p idx="1">   </p><p idx="2"><blk>第三段</blk></p></body></html>`
	paras, idxs, _ := appMarkupToParagraphs(markup)
	if len(paras) != 2 || paras[0] != "第一段" || paras[1] != "第三段" {
		t.Fatalf("paras = %v", paras)
	}
	if len(idxs) != 2 || idxs[0] != 0 || idxs[1] != 2 {
		t.Fatalf("paragraph indices = %v, want [0 2]", idxs)
	}

	var mu sync.Mutex
	var lastLikeAction int
	var lastLikeCookie string
	unauthLike := false

	svc := newCommentTestService(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/service/2/device_register/":
			http.NotFound(w, r)
		case "/novel/commentapi/idea/list/" + itemID + "/v1/":
			if r.URL.Query().Get("book_id") != bookID || r.URL.Query().Get("item_id") != itemID {
				t.Errorf("idea/list query = %v", r.URL.Query())
			}
			_, _ = w.Write([]byte(`{
				"code": 0,
				"data": {
					"data": {
						"0": {"count": 108306, "is_author_comment": true},
						"2": {"count": 520, "is_author_comment": false},
						"10000": {"count": 169, "is_author_comment": false}
					}
				}
			}`))
		case "/novel/commentapi/comment/list/" + itemID + "/v1/":
			if r.Header.Get("Comment-Source") != "2" || r.Header.Get("Server-Channel") != "0" {
				t.Errorf("unexpected para headers: cs=%q sc=%q", r.Header.Get("Comment-Source"), r.Header.Get("Server-Channel"))
			}
			raw, _ := io.ReadAll(r.Body)
			var req struct {
				GroupType     int `json:"group_type"`
				CommentType   int `json:"comment_type"`
				Sort          int `json:"sort"`
				BusinessParam struct {
					BookID      string `json:"book_id"`
					ItemID      string `json:"item_id"`
					ParaIndex   int    `json:"para_index"`
					Version     string `json:"version"`
					ItemVersion string `json:"item_version"`
				} `json:"business_param"`
			}
			_ = json.Unmarshal(raw, &req)
			if req.GroupType != ParagraphCommentGroupType || req.CommentType != ParagraphCommentType ||
				req.BusinessParam.Version != "1" || req.BusinessParam.ItemVersion != "1" {
				t.Errorf("unexpected para request: %+v", req)
			}
			text := "梦始地"
			if req.BusinessParam.ParaIndex == TitleParaIndex {
				text = "开始二刷"
			}
			_, _ = w.Write([]byte(`{
				"code": 0,
				"data": {
					"common_list_info": {"cursor": "3", "has_more": true, "total": 169},
					"extra": {"para_content": "一个老旧的钨丝灯被黑色的电线悬在屋子中央。"},
					"data_list": [{
						"comment": {
							"comment_id": "` + commentID + `",
							"common": {
								"status": 1,
								"group_id": "` + itemID + `",
								"create_timestamp": 1692685435,
								"content": {"text": "` + text + `"},
								"user_info": {"base_info": {"user_name": "齐夏"}, "user_tag": {"is_author": false}}
							},
							"expand": {"book_id": "` + bookID + `"},
							"stat": {"digg_count": 99, "reply_count": 4}
						}
					}]
				}
			}`))
		case "/novel/commentapi/reply/list/" + commentID + "/v1/":
			if r.Header.Get("Comment-Source") != "502" {
				t.Errorf("expected Comment-Source=502 for paragraph reply, got %q", r.Header.Get("Comment-Source"))
			}
			_, _ = w.Write([]byte(`{
				"code": 0,
				"data": {
					"comment_list_info": {"cursor": "2", "has_more": false, "total": 2},
					"reply_list": [{
						"reply_id": "7270028228298809999",
						"reply_to_reply_id": "7270028228298808888",
						"reply_to_user_info": {"base_info": {"user_name": "林檎"}},
						"Common": {
							"status": 1,
							"create_timestamp": 1692685500,
							"content": {"text": "十日终焉启动！"},
							"user_info": {"base_info": {"user_name": "乔家劲"}, "user_tag": {"is_author": true}}
						},
						"stat": {"digg_count": 15}
					}]
				}
			}`))
		case "/novel/commentapi/comment/do_action/v1/":
			raw, _ := io.ReadAll(r.Body)
			var req struct {
				ActionType  int    `json:"action_type"`
				CommentID   string `json:"comment_id"`
				CommentType int    `json:"comment_type"`
				ObjectType  int    `json:"object_type"`
			}
			_ = json.Unmarshal(raw, &req)
			mu.Lock()
			lastLikeAction = req.ActionType
			lastLikeCookie = r.Header.Get("Cookie")
			reject := unauthLike
			mu.Unlock()
			if reject {
				_, _ = w.Write([]byte(`{"code":103006,"message":"用户未登录"}`))
				return
			}
			_, _ = w.Write([]byte(`{"code":0,"message":"请求成功"}`))
		default:
			http.NotFound(w, r)
		}
	})

	ctx := context.Background()
	sum, err := svc.ChapterCommentSummary(ctx, bookID, itemID)
	if err != nil {
		t.Fatalf("ChapterCommentSummary: %v", err)
	}
	if sum.Counts[0] != 108306 || !sum.Paragraphs[0].IsAuthorComment || sum.Counts[2] != 520 || sum.TitleCount != 169 || sum.TotalCount != 108995 {
		t.Fatalf("unexpected summary: %+v", sum)
	}

	counts, err := svc.ParagraphCommentCounts(ctx, bookID, itemID)
	if err != nil || counts[0] != 108306 {
		t.Fatalf("ParagraphCommentCounts: counts=%v err=%v", counts, err)
	}

	paraPage, err := svc.ParagraphComments(ctx, bookID, itemID, 0, "", CommentSortHot)
	if err != nil {
		t.Fatalf("ParagraphComments: %v", err)
	}
	if len(paraPage.Items) != 1 || paraPage.Items[0].Text != "梦始地" || !strings.Contains(paraPage.ParaQuote, "钨丝灯") {
		t.Fatalf("unexpected paraPage: %+v", paraPage)
	}

	chapPage, err := svc.ChapterComments(ctx, bookID, itemID, "", CommentSortHot)
	if err != nil || len(chapPage.Items) != 1 || chapPage.Items[0].Text != "开始二刷" {
		t.Fatalf("unexpected chapPage: page=%+v err=%v", chapPage, err)
	}

	replies, err := svc.CommentReplies(ctx, bookID, itemID, commentID, "", ParagraphCommentGroupType, ParagraphCommentType)
	if err != nil {
		t.Fatalf("CommentReplies: %v", err)
	}
	if len(replies.Items) != 1 || replies.Items[0].ReplyTo != "林檎" || !replies.Items[0].IsAuthor {
		t.Fatalf("unexpected replies: %+v", replies)
	}

	// Signed-out LikeComment must fail with ErrAuthRequired immediately.
	if err := svc.LikeComment(ctx, commentID, ParagraphCommentType, true); !errors.Is(err, ErrAuthRequired) {
		t.Fatalf("signed-out LikeComment err = %v, want ErrAuthRequired", err)
	}

	// Configure Fanqie session cookie and verify like (action_type=8) and unlike (action_type=9).
	if _, err := svc.SetAuthCookieString("sessionid=test_fanqie_sess_123; uid_tt=42"); err != nil {
		t.Fatalf("SetAuthCookieString: %v", err)
	}
	if err := svc.LikeComment(ctx, commentID, ParagraphCommentType, true); err != nil {
		t.Fatalf("LikeComment true: %v", err)
	}
	mu.Lock()
	if lastLikeAction != 8 || !strings.Contains(lastLikeCookie, "sessionid=test_fanqie_sess_123") {
		mu.Unlock()
		t.Fatalf("like action=%d cookie=%q", lastLikeAction, lastLikeCookie)
	}
	mu.Unlock()

	if err := svc.LikeComment(ctx, commentID, ParagraphCommentType, false); err != nil {
		t.Fatalf("LikeComment false: %v", err)
	}
	mu.Lock()
	if lastLikeAction != 9 {
		mu.Unlock()
		t.Fatalf("unlike action=%d, want 9", lastLikeAction)
	}
	unauthLike = true
	mu.Unlock()

	if err := svc.LikeComment(ctx, commentID, ParagraphCommentType, true); !errors.Is(err, ErrAuthRequired) {
		t.Fatalf("upstream 103006 err = %v, want ErrAuthRequired", err)
	}
}

func TestLiveFanqieComments(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	if os.Getenv("FQ_LIVE_COMMENTS") == "" {
		t.Skip("set FQ_LIVE_COMMENTS=1 to run live Fanqie comments verification")
	}

	cfg := DefaultConfig(t.TempDir())
	cfg.DisableOHG = true
	svc, err := NewService(cfg)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// 《十日终焉》
	const bookID = "7143038691944959011"
	toc, err := svc.Directory(ctx, BuiltinSourceID, bookID, false)
	if err != nil || len(toc.Chapters) == 0 {
		t.Fatalf("Directory: err=%v chapters=%d", err, len(toc.Chapters))
	}
	itemID := toc.Chapters[0].ItemID

	// 1. Book reviews (Hot & Latest)
	hotBook, err := svc.BookComments(ctx, bookID, "", CommentSortHot)
	if err != nil {
		t.Fatalf("BookComments Hot: %v", err)
	}
	if len(hotBook.Items) == 0 || hotBook.Total < 1000 {
		t.Fatalf("BookComments Hot empty: items=%d total=%d", len(hotBook.Items), hotBook.Total)
	}
	t.Logf("Live BookComments Hot: total=%d items=%d first=%q", hotBook.Total, len(hotBook.Items), hotBook.Items[0].Author)

	latestBook, err := svc.BookComments(ctx, bookID, "", CommentSortLatest)
	if err != nil || len(latestBook.Items) == 0 {
		t.Fatalf("BookComments Latest: err=%v items=%d", err, len(latestBook.Items))
	}
	t.Logf("Live BookComments Latest: items=%d cursor=%q first=%q", len(latestBook.Items), latestBook.Cursor, latestBook.Items[0].Author)

	// 2. Per-paragraph comment counts (段评气泡)
	sum, err := svc.ChapterCommentSummary(ctx, bookID, itemID)
	if err != nil {
		t.Fatalf("ChapterCommentSummary: %v", err)
	}
	if len(sum.Counts) < 10 || sum.Counts[0] < 100 || sum.TitleCount <= 0 {
		t.Fatalf("unexpected live ChapterCommentSummary: len=%d p0=%d title=%d", len(sum.Counts), sum.Counts[0], sum.TitleCount)
	}
	t.Logf("Live ChapterCommentSummary: paragraphs=%d p0=%d title=%d total=%d", len(sum.Counts), sum.Counts[0], sum.TitleCount, sum.TotalCount)

	// 3. Paragraph comments (Hot & Latest) + Chapter-title comments
	paraHot, err := svc.ParagraphComments(ctx, bookID, itemID, 0, "", CommentSortHot)
	if err != nil || len(paraHot.Items) == 0 {
		t.Fatalf("ParagraphComments Hot: err=%v items=%d", err, len(paraHot.Items))
	}
	t.Logf("Live ParagraphComments[0] Hot: total=%d quote=%q first=%q", paraHot.Total, paraHot.ParaQuote, paraHot.Items[0].Text)

	paraLatest, err := svc.ParagraphComments(ctx, bookID, itemID, 0, "", CommentSortLatest)
	if err != nil || len(paraLatest.Items) == 0 {
		t.Fatalf("ParagraphComments Latest: err=%v items=%d", err, len(paraLatest.Items))
	}
	t.Logf("Live ParagraphComments[0] Latest: total=%d first=%q", paraLatest.Total, paraLatest.Items[0].Text)

	chapHot, err := svc.ChapterComments(ctx, bookID, itemID, "", CommentSortHot)
	if err != nil || len(chapHot.Items) == 0 {
		t.Fatalf("ChapterComments Hot: err=%v items=%d", err, len(chapHot.Items))
	}
	t.Logf("Live ChapterComments Hot: total=%d first=%q", chapHot.Total, chapHot.Items[0].Text)

	// 4. Nested floor replies (楼中楼)
	var target *Comment
	for i := range hotBook.Items {
		if hotBook.Items[i].ReplyCount > 0 {
			target = &hotBook.Items[i]
			break
		}
	}
	if target != nil {
		reps, err := svc.CommentReplies(ctx, bookID, bookID, target.ID, "", BookCommentGroupType, BookCommentType)
		if err != nil || len(reps.Items) == 0 {
			t.Fatalf("CommentReplies: err=%v items=%d", err, len(reps.Items))
		}
		t.Logf("Live CommentReplies for %s: total=%d items=%d first=%q", target.ID, reps.Total, len(reps.Items), reps.Items[0].Text)
	}
}
