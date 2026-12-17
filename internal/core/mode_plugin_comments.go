package core

import (
	"context"
	"errors"

	"douyin/internal/plugin"
)

func (p *pluginMode) Comments(ctx context.Context, id, cursor string) (CommentPage, error) {
	return p.pluginComments(ctx, id, cursor, "")
}

func (p *pluginMode) CommentReplies(ctx context.Context, id, replyID, cursor string) (CommentPage, error) {
	return p.pluginComments(ctx, id, cursor, replyID)
}

// The API carries one cursor. The script hook keeps the root list and each
// thread separate, and reports their continuation tokens in different fields.
func (p *pluginMode) pluginComments(ctx context.Context, id, cursor, root string) (CommentPage, error) {
	reader, ok := p.inst.(plugin.Commenter)
	if !ok || !plugin.IsHanime(string(p.mode)) || !p.manifest().HasCapability(plugin.CapComments) {
		return CommentPage{}, ErrUnsupported("该模式没有评论")
	}
	listCursor, replyCursor := cursor, ""
	if root != "" {
		listCursor, replyCursor = "", cursor
	}
	page, err := reader.Comments(ctx, id, listCursor, root, replyCursor)
	if errors.Is(err, plugin.ErrUnsupported) {
		return CommentPage{}, ErrUnsupported("该模式没有评论")
	}
	if err != nil {
		return CommentPage{}, err
	}

	out := CommentPage{Items: []Comment{}}
	next, more := page.Cursor, page.HasMore
	if root == "" {
		for _, item := range page.Comments {
			out.Items = append(out.Items, p.pluginComment(item))
		}
	} else {
		next, more = page.ReplyCursor, page.ReplyHasMore
		for _, reply := range page.Replies {
			item := p.pluginComment(reply.CommentItem)
			item.ReplyTo = reply.ReplyTo
			out.Items = append(out.Items, item)
		}
	}
	if more && next != "" && next != cursor {
		out.HasMore, out.NextCursor = true, next
	}
	return out, nil
}

func (p *pluginMode) pluginComment(item plugin.CommentItem) Comment {
	c := Comment{
		ID: item.ID, Author: item.Author, Avatar: p.e.ImageURL(p.mode, item.Avatar),
		Text: item.Text, TimeText: item.TimeText, Location: item.Location,
		LikeCount: item.LikeCount, ReplyCount: item.ReplyCount,
		IsAuthor: item.IsAuthor, Pinned: item.Pinned,
	}
	for _, raw := range item.Images {
		if raw != "" {
			c.Images = append(c.Images, p.e.ImageURL(p.mode, raw))
		}
	}
	return c
}
