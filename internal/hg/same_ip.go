package hg

import (
	"context"
	"encoding/json"
	"slices"
)

// The detail page's 系列剧 row names, beside the seasons, the novel a series
// comes from, and that novel lists every work adapted from it for each app:
// related_bookids is {app id: {book type: [series id]}}. 与君候晴光 finds
// 步步陷爱，原来可以这么甜 there, which no title search does (#1626).
const (
	planPath     = "/reading/bookapi/plan/v1/"
	hongguoAppID = "8662"
)

// sameIPIDs reads the 红果 works of a 系列剧 answer: 短剧 (203) and 漫剧 (205)
// alike, newest first, as their ids are in order of publishing.
func sameIPIDs(raw []byte) []string {
	var env struct {
		Cells []struct {
			Books []struct {
				Related string `json:"related_bookids"`
			} `json:"book_data"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &env) != nil {
		return nil
	}
	var out []string
	for _, cell := range env.Cells {
		for _, book := range cell.Books {
			var byApp map[string]map[string][]json.Number
			if json.Unmarshal([]byte(book.Related), &byApp) != nil {
				continue
			}
			for _, bt := range []string{"203", "205"} {
				for _, id := range byApp[hongguoAppID][bt] {
					out = append(out, id.String())
				}
			}
		}
	}
	slices.Sort(out)
	slices.Reverse(out)
	return slices.Compact(out)
}

func (c *Client) noteSameIP(seriesID string, ids []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sameIP == nil || len(c.sameIP) >= maxContentTypes {
		c.sameIP = make(map[string][]string)
	}
	c.sameIP[seriesID] = ids
}

// SameIP answers from the row Seasons read, and reads it when it has not.
func (c *Client) SameIP(ctx context.Context, seriesID string) ([]string, error) {
	c.mu.RLock()
	ids, ok := c.sameIP[seriesID]
	c.mu.RUnlock()
	if ok {
		return ids, nil
	}
	if _, err := c.Seasons(ctx, seriesID); err != nil {
		return nil, err
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.sameIP[seriesID], nil
}
