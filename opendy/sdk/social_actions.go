package sdk

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

const (
	videoDiggPath   = "/aweme/v1/commit/item/digg/"
	commentDiggPath = "/aweme/v1/comment/digg/"
	formContentType = "application/x-www-form-urlencoded"
)

// LikeAweme likes (like=true) or unlikes (like=false) a video via the App's
// native POST /aweme/v1/commit/item/digg/ endpoint.
//
// Douyin's App client sends channel_id=5200 on this path; using channel_id=0
// returns status_code=0 without actually changing the like. type=1 likes and
// type=0 cancels a like (verified against /aweme/v1/aweme/detail/ user_digged).
// It needs a logged-in session (ideally a session carrying its bound DeviceID,
// InstallID, DeviceType and UserAgent so requests match the session's device).
func (c *Client) LikeAweme(ctx context.Context, awemeID string, like bool) error {
	if awemeID == "" {
		return fmt.Errorf("%w: aweme_id is required", ErrInvalidOptions)
	}
	diggType := "0"
	if like {
		diggType = "1"
	}
	form := url.Values{
		"aweme_id":   {awemeID},
		"type":       {diggType},
		"channel_id": {"5200"},
		"city":       {""},
		"activity":   {"0"},
	}
	body, err := c.signedRequest(ctx, http.MethodPost, c.detailOrigin, videoDiggPath, nil, formContentType, []byte(form.Encode()))
	if err != nil {
		return err
	}
	return checkJSONStatus(body, videoDiggPath)
}

// LikeComment likes (like=true) or unlikes (like=false) a comment via GET
// /aweme/v1/comment/digg/. digg_type is 1 for like and 2 for cancel-like
// (Douyin rejects digg_type=0 for cancelling comment likes).
func (c *Client) LikeComment(ctx context.Context, awemeID, commentID string, like bool) error {
	if awemeID == "" || commentID == "" {
		return fmt.Errorf("%w: aweme_id and comment_id are required", ErrInvalidOptions)
	}
	diggType := "2"
	if like {
		diggType = "1"
	}
	query := [][2]string{
		{"cid", commentID},
		{"aweme_id", awemeID},
		{"digg_type", diggType},
		{"channel_id", "0"},
	}
	body, err := c.signedRequest(ctx, http.MethodGet, c.detailOrigin, commentDiggPath, query, "", nil)
	if err != nil {
		return err
	}
	return checkJSONStatus(body, commentDiggPath)
}
