package dy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	searchLiveProbeMax         = 4
	searchLiveProbeConcurrency = 2
	searchLiveProbeTimeout     = 4 * time.Second
)

// enrichSearchUsersLive cross-checks top offline-looking searched accounts
// against /aweme/v1/web/user/profile/other/ so recently-started streamers show
// live immediately even when Douyin's search index lags by 10+ minutes (#1301).
// Probing is strictly bounded in count, concurrency, and duration, and aborts
// immediately on verify/login challenges to avoid triggering anti-bot limits.
func (c *Client) enrichSearchUsersLive(ctx context.Context, keyword string, users []User) []User {
	if c == nil || c.http == nil || len(users) == 0 {
		return users
	}
	indices := selectSearchLiveProbeIndices(keyword, users, searchLiveProbeMax)
	if len(indices) == 0 {
		return users
	}
	out := slices.Clone(users)
	probeCtx, cancel := context.WithTimeout(ctx, searchLiveProbeTimeout)
	defer cancel()

	jobs := make(chan int, len(indices))
	for _, idx := range indices {
		jobs <- idx
	}
	close(jobs)

	var mu sync.Mutex
	workers := min(searchLiveProbeConcurrency, len(indices))
	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for idx := range jobs {
				if probeCtx.Err() != nil {
					return
				}
				u := out[idx]
				fresh, err := c.ProfileContext(probeCtx, u.ID)
				if err != nil {
					if errors.Is(err, ErrVerify) || errors.Is(err, ErrNeedLogin) {
						cancel()
						return
					}
					continue
				}
				if fresh.Live == nil {
					continue
				}
				liveCopy := *fresh.Live
				liveCopy.Author = firstNonEmpty(liveCopy.Author, u.Name)
				liveCopy.AuthorID = firstNonEmpty(liveCopy.AuthorID, u.ID)
				liveCopy.AuthorUID = firstNonEmpty(liveCopy.AuthorUID, u.UID)
				liveCopy.Avatar = firstNonEmpty(liveCopy.Avatar, u.Avatar)
				liveCopy.AuthorFollow = max(liveCopy.AuthorFollow, u.FollowStatus)
				mu.Lock()
				out[idx].Live = &liveCopy
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return out
}

// selectSearchLiveProbeIndices picks up to limit offline user indices to probe,
// prioritizing exact and substring matches on keyword before leading search hits.
func selectSearchLiveProbeIndices(keyword string, users []User, limit int) []int {
	if limit <= 0 || len(users) == 0 {
		return nil
	}
	kw := strings.ToLower(strings.TrimSpace(keyword))
	picked := make(map[int]bool, limit)
	out := make([]int, 0, min(limit, len(users)))
	add := func(i int) bool {
		if picked[i] {
			return false
		}
		u := users[i]
		if u.ID == "" || u.Live != nil {
			return false
		}
		picked[i] = true
		out = append(out, i)
		return len(out) >= limit
	}
	if kw != "" {
		for i, u := range users {
			if strings.EqualFold(strings.TrimSpace(u.Name), kw) || strings.EqualFold(strings.TrimSpace(u.Handle), kw) {
				if add(i) {
					return out
				}
			}
		}
		for i, u := range users {
			if strings.Contains(strings.ToLower(u.Name), kw) || strings.Contains(strings.ToLower(u.Handle), kw) {
				if add(i) {
					return out
				}
			}
		}
	}
	for i := range users {
		if add(i) {
			return out
		}
	}
	return out
}

// liveRoomReflowPreview fetches room metadata (including web_rid) from the
// reflow info endpoint when a profile reports live_status=1 + room_id_str
// without embedding room_data.
func (c *Client) liveRoomReflowPreview(ctx context.Context, roomID, secUID string) (Video, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, liveReflowAddress(roomID, secUID), nil)
	if err != nil {
		return Video{}, err
	}
	req.Header.Set("User-Agent", liveMobileUA)
	resp, err := c.http.Do(req)
	if err != nil {
		return Video{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Video{}, fmt.Errorf("reflow %s", resp.Status)
	}
	var r struct {
		StatusCode int `json:"status_code"`
		Data       struct {
			Room json.RawMessage `json:"room"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxShareBytes)).Decode(&r); err != nil {
		return Video{}, fmt.Errorf("reflow: %w", err)
	}
	if r.StatusCode != 0 || len(r.Data.Room) == 0 {
		return Video{}, fmt.Errorf("reflow: status %d", r.StatusCode)
	}
	v, ok := decodeRoom(r.Data.Room, false)
	if !ok {
		return Video{}, fmt.Errorf("reflow: %w", ErrLiveEnded)
	}
	if v.Live.RoomID == "" {
		v.Live.RoomID = roomID
	}
	if v.Live.WebRID == "" {
		return Video{}, errors.New("reflow: missing web_rid")
	}
	v.ID = "live:" + firstNonEmpty(v.Live.RoomID, v.Live.WebRID)
	return v, nil
}
