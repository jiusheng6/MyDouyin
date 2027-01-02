package dy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
)

// LiveGuest is another anchor, or a viewer, on mic in a live room.
type LiveGuest struct {
	MicID    string // what the picture's layout goes by (media.LiveSeat.ID)
	SecUID   string
	Nickname string
	Avatar   string
	RoomID   string // the room of their own they are live in, "" for none
}

// liveMicOn is the link_status of who is connected, not only asked.
const liveMicOn = 2

// LiveGuests lists who is on mic in room besides its host. Douyin tells a
// guest too, without a signature or the host's ID (read 2027-01-01 in 10 rooms of
// 2 to 9); it knows no names in 多人聊天室, which come back as nobody.
func (c *Client) LiveGuests(ctx context.Context, room Live) ([]LiveGuest, error) {
	const path = "/webcast/linkmic/list/"
	if room.RoomID == "" {
		return nil, errors.New("dy: empty live room_id")
	}
	b, err := c.liveWebGet(ctx, path, liveWebQuery+"&room_id="+url.QueryEscape(room.RoomID), room.WebRID)
	if err != nil {
		return nil, err
	}
	var r struct {
		StatusCode int `json:"status_code"`
		Data       struct {
			User []struct {
				MicID  string `json:"linkmic_id_str"`
				Status int    `json:"link_status"`
				User   struct {
					ID       string `json:"id_str"`
					SecUID   string `json:"sec_uid"`
					Nickname string
					Avatar   addr `json:"avatar_thumb"`
					Own      struct {
						RoomIDs []string `json:"room_ids_str"`
					} `json:"own_room"`
				}
			}
		}
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("dy: %s: %w", path, err)
	}
	if r.StatusCode != 0 {
		return nil, fmt.Errorf("dy: %s: status %d", path, r.StatusCode)
	}
	var out []LiveGuest
	for _, u := range r.Data.User {
		ids := u.User.Own.RoomIDs
		if u.Status != liveMicOn || u.User.Nickname == "" || u.User.ID == room.OwnerID || slices.Contains(ids, room.RoomID) {
			continue
		}
		g := LiveGuest{MicID: u.MicID, SecUID: u.User.SecUID, Nickname: u.User.Nickname, Avatar: u.User.Avatar.first()}
		if len(ids) > 0 {
			g.RoomID = ids[0]
		}
		out = append(out, g)
	}
	return out, nil
}

// LiveRoomByID is LiveRoom for a room known by its room_id alone, which
// live.douyin.com does not take (status 4001038).
func (c *Client) LiveRoomByID(ctx context.Context, roomID, secUID string) (Video, error) {
	v, err := c.liveRoomReflowPreview(ctx, roomID, secUID)
	if err != nil {
		return Video{}, err
	}
	return c.LiveRoom(ctx, v.Live.WebRID)
}
