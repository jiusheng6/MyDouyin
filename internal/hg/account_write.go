package hg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Write-side comment and review endpoints (APK 7.5.1.32):
//   - /novel/commentapi/comment/add/v1/  (AddCommentRequest)
//   - /novel/commentapi/reply/add/v1/    (AddReplyRequest)
//   - /novel/commentapi/comment/do_action/v1/ (DoActionRequest)
//   - /reading/ugc/novel_comment/digg/v1/ (DiggRequest)
//
// Enum values verified in the APK:
//   - UgcRelativeType.SeriesVideo = 30, Book = 1
//   - UgcCommentGroupTypeOutter.NewItem = 4, Book = 2 (list calls name this
//     field comment_type; add requests carry it as data_type)
//   - UgcNovelCommentType.UserActualComment = 0
//   - UgcCommentCommitSourceEnum: NovelItemCommentAdd = 3, NovelItemReplyAdd = 9
//
// Posted for real on 2026-12-31: a review is a comment/add too, of data_type 2
// and commit source 3 (1 and 2 answer 103008 无社区功能). The older
// /reading/ugc/novel_comment/add/v1/ says SUCCESS but files it as an episode
// comment without its score, which no list shows.
//   - UgcActionType: Agree = 8, CancelAgree = 9; UgcActionObjectType.Comment = 2
//   - DiggTargetType.Comment = 1; DiggActionType: Digg = 1, UnDigg = 3
const (
	ugcRelativeSeriesVideo = 30
	ugcRelativeBook        = 1
	ugcDataTypeNewItem     = 4
	ugcDataTypeBookReview  = 2
	ugcNovelUserComment    = 0
	commitSourceItemAdd    = 3
	commitSourceItemReply  = 9
	ugcActionAgree         = 8
	ugcActionCancelAgree   = 9
	ugcObjectTypeComment   = 2
	diggTargetTypeComment  = 1
	diggActionLike         = 1
	diggActionUnlike       = 3
	maxCommentWriteRunes   = 1000
)

var episodeCommentWriteHeaders = map[string]string{
	"Comment-Source": "4", "Server-Channel": "18", "Sdk-Version": "2",
}

var reviewWriteHeaders = map[string]string{
	"Comment-Source": "1", "Server-Channel": "34", "Sdk-Version": "2",
}

func cleanCommentText(text string) (string, error) {
	text = strings.TrimSpace(text)
	switch n := len([]rune(text)); {
	case n == 0:
		return "", errors.New("评论内容不能为空")
	case n > maxCommentWriteRunes:
		return "", fmt.Errorf("评论最多 %d 个字，现在 %d 个", maxCommentWriteRunes, n)
	}
	return text, nil
}

// PostEpisodeComment posts a normal comment on one episode, as opposed to
// SendDanmaku which posts a timed scrolling bullet on the same endpoint.
func (s *AccountService) PostEpisodeComment(ctx context.Context, seriesID, episodeID, text string) (Comment, error) {
	text, err := cleanCommentText(text)
	if err != nil {
		return Comment{}, err
	}
	if !isNumericID(seriesID) || !isNumericID(episodeID) {
		return Comment{}, errors.New("剧集编号无效")
	}
	sess, _ := s.snapshot()
	if sess == nil {
		return Comment{}, ErrNotLoggedIn
	}
	obj, err := s.callWith(ctx, sess, http.MethodPost, "/novel/commentapi/comment/add/v1/", nil, map[string]any{
		"aid":           json.Number(appAID),
		"group_id":      episodeID,
		"group_type":    ugcRelativeSeriesVideo,
		"data_type":     ugcDataTypeNewItem,
		"comment_type":  ugcNovelUserComment,
		"commit_source": commitSourceItemAdd,
		"text":          text,
		"rich_text":     []any{},
		"business_param": map[string]any{
			"book_id": seriesID,
		},
	}, episodeCommentWriteHeaders)
	if err != nil {
		return Comment{}, refusalInWords(err)
	}
	return parseWrittenComment(obj, text, s.now())
}

// ReplyEpisodeComment posts a reply to commentID on episodeID. A non-empty
// replyToReplyID targets a nested reply in that floor.
func (s *AccountService) ReplyEpisodeComment(ctx context.Context, seriesID, episodeID, commentID, replyToReplyID, text string) (Comment, error) {
	text, err := cleanCommentText(text)
	if err != nil {
		return Comment{}, err
	}
	commentID = strings.TrimSpace(commentID)
	if !isNumericID(seriesID) || !isNumericID(episodeID) || commentID == "" || len(commentID) > 120 {
		return Comment{}, errors.New("评论回复参数无效")
	}
	sess, _ := s.snapshot()
	if sess == nil {
		return Comment{}, ErrNotLoggedIn
	}
	payload := map[string]any{
		"aid":                 json.Number(appAID),
		"commit_source":       commitSourceItemReply,
		"group_id":            episodeID,
		"group_type":          ugcRelativeSeriesVideo,
		"data_type":           ugcDataTypeNewItem,
		"text":                text,
		"rich_text":           []any{},
		"reply_to_comment_id": commentID,
		"business_param": map[string]any{
			"book_id": seriesID,
		},
	}
	if r2 := strings.TrimSpace(replyToReplyID); r2 != "" {
		if len(r2) > 120 {
			return Comment{}, errors.New("评论回复参数无效")
		}
		payload["reply_to_replyid"] = r2
		payload["parent_reply_id"] = r2
	}
	obj, err := s.callWith(ctx, sess, http.MethodPost, "/novel/commentapi/reply/add/v1/", nil, payload, episodeCommentWriteHeaders)
	if err != nil {
		return Comment{}, refusalInWords(err)
	}
	c, err := parseWrittenComment(obj, text, s.now())
	if err != nil {
		return Comment{}, err
	}
	if c.ReplyTo == "" {
		c.ReplyTo = replyToReplyID
	}
	return c, nil
}

// LikeCommentByID likes (like=true) or cancels a like (like=false) on a normal
// episode comment. groupID is the episode id of that comment thread when known.
func (s *AccountService) LikeCommentByID(ctx context.Context, commentID, groupID string, like bool) error {
	commentID = strings.TrimSpace(commentID)
	if commentID == "" || len(commentID) > 120 {
		return errors.New("评论编号无效")
	}
	sess, _ := s.snapshot()
	if sess == nil {
		return ErrNotLoggedIn
	}
	action := ugcActionCancelAgree
	if like {
		action = ugcActionAgree
	}
	// groupID is accepted for caller context; DoActionRequest identifies the
	// target by comment_id/object_id (as in the app's list like action).
	_ = groupID
	payload := map[string]any{
		"action_type":  action,
		"object_type":  ugcObjectTypeComment,
		"object_id":    commentID,
		"comment_id":   commentID,
		"comment_type": ugcDataTypeNewItem,
	}
	_, err := s.callWith(ctx, sess, http.MethodPost, "/novel/commentapi/comment/do_action/v1/", nil, payload, episodeCommentWriteHeaders)
	return err
}

// PostSeriesReview publishes a 剧评 with a 10-point score for seriesID.
func (s *AccountService) PostSeriesReview(ctx context.Context, seriesID string, score int, text string) (Comment, error) {
	text, err := cleanCommentText(text)
	if err != nil {
		return Comment{}, err
	}
	if !isNumericID(seriesID) {
		return Comment{}, errors.New("剧集编号无效")
	}
	if score < 1 || score > 10 {
		return Comment{}, errors.New("剧评评分需在 1 到 10 之间")
	}
	sess, _ := s.snapshot()
	if sess == nil {
		return Comment{}, ErrNotLoggedIn
	}
	obj, err := s.callWith(ctx, sess, http.MethodPost, "/novel/commentapi/comment/add/v1/", nil, map[string]any{
		"aid":           json.Number(appAID),
		"group_id":      seriesID,
		"group_type":    ugcRelativeBook,
		"data_type":     ugcDataTypeBookReview,
		"comment_type":  ugcNovelUserComment,
		"commit_source": commitSourceItemAdd,
		"text":          text,
		"rich_text":     []any{},
		"business_param": map[string]any{
			"book_id": seriesID,
			"score":   score,
		},
	}, reviewWriteHeaders)
	if err != nil {
		return Comment{}, refusalInWords(err)
	}
	c, err := parseWrittenComment(obj, text, s.now())
	if err != nil {
		return Comment{}, err
	}
	c.Score = strconv.Itoa(score)
	return c, nil
}

// LikeSeriesReview likes (like=true) or unlikes (like=false) a 剧评.
func (s *AccountService) LikeSeriesReview(ctx context.Context, seriesID, commentID string, like bool) error {
	commentID = strings.TrimSpace(commentID)
	if !isNumericID(seriesID) || commentID == "" || len(commentID) > 120 {
		return errors.New("剧评点赞参数无效")
	}
	sess, _ := s.snapshot()
	if sess == nil {
		return ErrNotLoggedIn
	}
	digg := diggActionUnlike
	if like {
		digg = diggActionLike
	}
	_, err := s.callWith(ctx, sess, http.MethodPost, "/reading/ugc/novel_comment/digg/v1/", nil, map[string]any{
		"book_id":     seriesID,
		"comment_id":  commentID,
		"target_type": diggTargetTypeComment,
		"digg_type":   digg,
	}, reviewWriteHeaders)
	return err
}

// parseWrittenComment reads the record from an add response: data.comment_info
// for a comment or review, data.reply for a reply, whose common is spelt
// Common. What it leaves out is filled from the request. One without an id was
// not confirmed as posted.
func parseWrittenComment(obj map[string]any, text string, now time.Time) (Comment, error) {
	out := Comment{Text: text, Author: "红果用户", CreatedAt: now}
	data := mapField(obj, "data")
	for _, m := range []map[string]any{data, mapField(data, "comment"), mapField(data, "comment_info"), mapField(data, "reply")} {
		if id := firstNonEmpty(stringField(m, "comment_id"), stringField(m, "reply_id")); id != "" && id != "0" {
			out.ID = id
		}
		common := mapField(m, "common")
		if common == nil {
			common = mapField(m, "Common")
		}
		if t := stringField(mapField(common, "content"), "text"); t != "" {
			out.Text = t
		}
		base := mapField(mapField(common, "user_info"), "base_info")
		out.Author = firstNonEmpty(stringField(base, "user_name"), out.Author)
		if avatar := firstNonEmpty(stringField(base, "user_avatar"), stringField(base, "expand_user_avatar")); isValidAvatarURL(avatar) {
			out.AvatarURL = avatar
		}
		if ts, ok := int64Field(common, "create_timestamp"); ok && ts > 0 {
			out.CreatedAt = parseTimestamp(ts)
		}
	}
	if out.ID == "" {
		return Comment{}, errors.New("红果没有确认，先别重发，稍后看看它有没有出现")
	}
	return out, nil
}
