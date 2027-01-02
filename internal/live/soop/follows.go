package soop

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"douyin/internal/live"
)

const (
	followsOrigin = "https://www.sooplive.com"
	// statusNotSignedIn answers no login, with code -10000, and a ticket it
	// cannot read.
	statusNotSignedIn = 515
)

// AccountFollows lists the account's 즐겨찾기 on air, from the one unpaged list
// the site's own 마이 page shows (#2005).
func (c *Client) AccountFollows(ctx context.Context) live.AccountFollows {
	if c.Cookies == nil || c.Cookies() == "" {
		return live.AccountFollows{Sync: live.FollowSignedOut}
	}
	rooms, err := c.followedLive(ctx)
	return live.AccountFollows{Sync: live.FollowSynced, Rooms: rooms, Err: err}
}

func (c *Client) followedLive(ctx context.Context) ([]live.RoomStatus, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.FollowsURL, nil)
	if err != nil {
		return nil, err
	}
	c.setWebHeaders(req)
	// It refuses the player's origin.
	req.Header.Set("Origin", followsOrigin)
	req.Header.Set("Referer", followsOrigin+"/")
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var data struct {
		Data []struct {
			UserID   string `json:"user_id"`
			UserNick string `json:"user_nick"`
			IsLive   bool   `json:"is_live"`
			Rooms    []struct {
				BroadNo json.RawMessage `json:"broad_no"` // a number, quoted or not
				Title   string          `json:"broad_title"`
				Image   string          `json:"broad_img"`
				Start   string          `json:"broad_start"` // Korea's clock
				Tags    []string        `json:"category_tags"`
			} `json:"broad_info"`
		} `json:"data"`
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, maxBodyBytes)).Decode(&data)
	switch {
	case resp.StatusCode == statusNotSignedIn:
		return nil, errLoginExpired
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("soop: follow list status %d", resp.StatusCode)
	case err != nil:
		return nil, fmt.Errorf("soop: follow list: %w", err)
	}
	now := time.Now()
	var rooms []live.RoomStatus
	for _, f := range data.Data {
		if !f.IsLive || len(f.Rooms) == 0 || !validID(normalizeID(f.UserID)) {
			continue
		}
		on := f.Rooms[0]
		rooms = append(rooms, live.RoomStatus{
			Platform: live.PlatformSOOP, RoomID: normalizeID(f.UserID), RealRoomID: strings.Trim(string(on.BroadNo), `"`),
			Anchor: strings.TrimSpace(f.UserNick), Title: strings.TrimSpace(on.Title), Category: firstCategory(on.Tags),
			Cover: absoluteImageURL(on.Image), State: live.StateLive, StartedAt: live.StartClock(on.Start, 9), CheckedAt: now,
		})
	}
	return rooms, nil
}
