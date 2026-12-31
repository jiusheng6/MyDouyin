package dy

import (
	"context"
	"errors"
	"log"
	"path/filepath"
	"strings"
	"time"

	oadapters "github.com/margbug01/opendy/adapters"
	"github.com/margbug01/opendy/adapters/httptransport"
	"github.com/margbug01/opendy/adapters/memstore"
	osdk "github.com/margbug01/opendy/sdk"
	omodel "github.com/margbug01/opendy/sdk/model"
)

// appCommentAPI is the App (aid=1128) comment reader opendy provides. Measured
// on Douyin 41.7.0 (2026-12-28) to answer anonymously with no CAPTCHA, no
// ticket guard and no guard.json: /aweme/v2/comment/list/ and
// /aweme/v1/comment/list/reply/ both return full pages on comments that hold
// replies. It reads without the web login's cookies, so it never asks Douyin
// to check a session that the web side has already put in a risky state.
type appCommentAPI interface {
	Comments(ctx context.Context, awemeID string, cursor int64, count int) (*omodel.CommentPage, error)
	CommentReplies(ctx context.Context, awemeID, commentID string, cursor int64, count int) (*omodel.CommentPage, error)
}

var errRepliesEmpty = errors.New("抖音没给回复，可能要重新扫码登录")

// EnableAppCommentFallback lets Comments and Replies read through the
// anonymous App API when the web path (and its pageGet fallback) cannot answer
// because of verification, missing ticket-guard material or empty replies.
// Enabled by the app at startup; unit tests opt in explicitly.
func (c *Client) EnableAppCommentFallback() {
	c.appCommentFallback.Store(true)
}

// AppCommentFallbackEnabled reports whether anonymous App comment/reply reads
// are enabled so desktop UI avoids warming or pinning a WebView for comments.
func (c *Client) AppCommentFallbackEnabled() bool {
	return c != nil && c.appCommentFallback.Load()
}

func (c *Client) appCommentFallbackOn(target string) bool {
	return c != nil && c.appCommentFallback.Load() && target == ""
}

func (c *Client) appCommentsSource() (appCommentAPI, error) {
	c.appCommentsMu.Lock()
	defer c.appCommentsMu.Unlock()
	if c.appComments != nil {
		return c.appComments, nil
	}
	if c.http == nil {
		return nil, errors.New("dy: no http client for app comment fallback")
	}
	opts := osdk.Options{
		Transport:     httptransport.NewWithClient(c.http),
		RetryAttempts: 2,
	}
	profilePath := ""
	if f, err := c.cookieFilePath(); err == nil {
		// Keep a separate anonymous device from appFeed's profile and never
		// install web cookies on it.
		profilePath = filepath.Join(filepath.Dir(f), "opendy-comment-device.json")
	} else {
		opts.ProfileStore = memstore.New()
	}
	sdk, err := oadapters.NewClient(profilePath, opts)
	if err != nil {
		return nil, err
	}
	c.appComments = sdk
	return c.appComments, nil
}

// appCommentsFallback asks the App API after the web read failed. On App
// failure it reports ok=false so the caller returns the web's original error
// (in particular ErrVerify, which the UI can still surface).
func (c *Client) appCommentsFallback(videoID, commentID string, prevCursor int, cursorOut *int) (out []Comment, more bool, ok bool) {
	if videoID == "" {
		return nil, false, false
	}
	api, err := c.appCommentsSource()
	if err != nil {
		return nil, false, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var page *omodel.CommentPage
	if commentID == "" {
		page, err = api.Comments(ctx, videoID, int64(prevCursor), 20)
	} else {
		page, err = api.CommentReplies(ctx, videoID, commentID, int64(prevCursor), 20)
	}
	if err != nil || page == nil {
		log.Printf("dy: App 评论兜底失败 (%s): %v", appCommentPathName(commentID == ""), err)
		return nil, false, false
	}
	out = make([]Comment, 0, len(page.Comments))
	for _, cm := range page.Comments {
		out = append(out, appCommentFromModel(cm))
	}
	more = page.HasMore && page.Cursor > int64(prevCursor)
	*cursorOut = int(page.Cursor)
	return out, more, true
}

func appCommentPathName(isComments bool) string {
	if isComments {
		return "评论"
	}
	return "回复"
}

// appCommentAvatar avoids HEIC-only avatars when a non-HEIC URL is available,
// since desktop WebView2 on Windows cannot render every .heic cover.
func appCommentAvatar(u omodel.User) string {
	heic := func(s string) bool {
		i := strings.IndexByte(s, '?')
		if i >= 0 {
			s = s[:i]
		}
		return strings.HasSuffix(strings.ToLower(s), ".heic")
	}
	if u.AvatarURL != "" && !heic(u.AvatarURL) {
		return u.AvatarURL
	}
	for _, s := range u.AvatarURLs {
		if s != "" && !heic(s) {
			return s
		}
	}
	if u.AvatarURL != "" {
		return u.AvatarURL
	}
	if len(u.AvatarURLs) > 0 {
		return u.AvatarURLs[0]
	}
	return ""
}

func appCommentFromModel(x omodel.Comment) Comment {
	extras := make([]commentExtra, 0, len(x.TextExtras))
	for _, t := range x.TextExtras {
		extras = append(extras, commentExtra{
			Start:  int(t.Start),
			End:    int(t.End),
			Type:   int(t.Type),
			SecUID: t.SecUID,
			Search: t.Hashtag,
		})
	}
	cm := Comment{
		ID:           x.ID,
		Author:       x.User.Nickname,
		AuthorID:     x.User.SecUID,
		AuthorHandle: x.User.Handle(),
		Avatar:       appCommentAvatar(x.User),
		Text:         x.Text,
		Place:        x.IPLabel,
		ReplyTo:      x.ReplyToUsername,
		ReplyToID:    x.ReplyToSecUID,
		Likes:        int(x.DiggCount),
		Replies:      int(x.ReplyTotal),
		Time:         time.Unix(x.CreateTime, 0),
		Liked:        x.Digged,
		Links:        comment{Text: x.Text, Extra: extras}.links(),
	}
	for _, u := range x.ImageURLs {
		if u != "" {
			cm.Pics = append(cm.Pics, CommentPic{Thumb: u, Origin: u})
		}
	}
	cm.Shown = append(cm.Shown, x.ReplyIDs...)
	return cm
}
