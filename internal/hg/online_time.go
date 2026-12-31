package hg

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"time"
)

// seriesPageURL is a series' page on 红果's site. Of all that answers for a
// series only it says when it came out: a detail's create_time is the upload,
// up to 75 days earlier. The two agreed with the 上新 calendar for 35 of 35
// series on 2026-12-30 (#1833).
const seriesPageURL = "https://www.hongguoduanju.com/detail"

var firstVisibleTime = regexp.MustCompile(`"first_visible_time":"?([1-9]\d{8,})`)

// OnlineTime is when a series came out.
func (c *Client) OnlineTime(ctx context.Context, seriesID string) (time.Time, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, seriesPageURL+"?series_id="+url.QueryEscape(seriesID), nil)
	if err != nil {
		return time.Time{}, err
	}
	req.Header.Set("User-Agent", passportUA)
	resp, err := c.imageClient().Do(req)
	if err != nil {
		return time.Time{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return time.Time{}, fmt.Errorf("hg: series page HTTP %d", resp.StatusCode)
	}
	page, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return time.Time{}, err
	}
	m := firstVisibleTime.FindSubmatch(page)
	if m == nil {
		return time.Time{}, errors.New("hg: series page without its online time")
	}
	at, err := strconv.ParseInt(string(m[1]), 10, 64)
	return time.Unix(at, 0), err
}
