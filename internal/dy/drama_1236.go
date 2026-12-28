package dy

import (
	"fmt"
	"net/url"
	"strings"
)

// DramaKind distinguishes official Douyin short dramas (短剧) from creator mixes (合集).
type DramaKind string

const (
	DramaKindSeries DramaKind = "series"
	DramaKindMix    DramaKind = "mix"
)

// Drama is one short drama or series listed on a creator's profile or collection (#1236).
type Drama struct {
	ID, Title, Desc, Cover, Author, AuthorID, StatusText string
	Kind                                                 DramaKind
	Updated, Total                                       int
	Plays                                                int64
	Finished                                             bool
}

func isDouyinHasMore(v flexID) bool { return v == "1" || strings.EqualFold(string(v), "true") }

type rawDramaAuthor struct {
	Nickname string `json:"nickname"`
	SecUID   string `json:"sec_uid"`
}
type rawSeriesStats struct {
	Updated int   `json:"updated_to_episode"`
	Total   int   `json:"total_episode"`
	Plays   int64 `json:"play_vv"`
}
type rawSeriesItem struct {
	ID     flexID         `json:"series_id"`
	Name   string         `json:"series_name"`
	Desc   string         `json:"desc"`
	Cover  addr           `json:"cover_url"`
	Author rawDramaAuthor `json:"author"`
	Stats  rawSeriesStats `json:"stats"`
	Stat   rawSeriesStats `json:"stat"`
	Status struct {
		Desc     string `json:"status_desc"`
		Finished flexID `json:"is_finished"`
		Code     int    `json:"status"`
	} `json:"status"`
}

func parseSeriesItems(list []rawSeriesItem, seen map[string]bool) (out []Drama) {
	for _, it := range list {
		id := strings.TrimSpace(string(it.ID))
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		updated, total, plays := max(it.Stats.Updated, it.Stat.Updated), max(it.Stats.Total, it.Stat.Total), max(it.Stats.Plays, it.Stat.Plays)
		statusDesc := strings.TrimSpace(it.Status.Desc)
		finished := isDouyinHasMore(it.Status.Finished) || it.Status.Code == 2 || strings.Contains(statusDesc, "完结")
		if finished && total > 0 && updated == 0 {
			updated = total
		}
		out = append(out, Drama{ID: id, Kind: DramaKindSeries, Title: strings.TrimSpace(it.Name), Desc: strings.TrimSpace(it.Desc),
			Cover: it.Cover.first(), Author: it.Author.Nickname, AuthorID: it.Author.SecUID, Updated: updated, Total: total, StatusText: statusDesc, Plays: plays, Finished: finished})
	}
	return out
}

// CreatorSeries pages through a creator's official Douyin short dramas (/aweme/v1/web/series/list/).
func (c *Client) CreatorSeries(secUID string) Pager[Drama] { return c.creatorSeries(secUID, "") }

func (c *Client) creatorSeries(secUID, extra string) Pager[Drama] {
	var cursor int64
	seen := map[string]bool{}
	return pager(func() ([]Drama, bool, error) {
		var r struct {
			status
			Cursor   int64           `json:"cursor"`
			HasMore  flexID          `json:"has_more"`
			Series   []rawSeriesItem `json:"series_infos"`
			Playlets []rawSeriesItem `json:"playlet_infos"`
		}
		if err := c.getJSONOrPage("/aweme/v1/web/series/list/", fmt.Sprintf("sec_user_id=%s&cursor=%d&count=20%s", url.QueryEscape(secUID), cursor, extra), &r); err != nil {
			return nil, false, err
		}
		raw := r.Series
		if len(raw) == 0 {
			raw = r.Playlets
		}
		more := isDouyinHasMore(r.HasMore) && r.Cursor != cursor && r.Cursor != 0 && len(raw) > 0
		cursor = r.Cursor
		return parseSeriesItems(raw, seen), more, nil
	})
}

// CreatorMixes pages through a creator's mixes. Douyin moved most of them to
// the short dramas' list, which gives them for read_new_mix alone, and left the
// others in the mixes' own; its page shows both, one after the other (seen
// 2026-12-27: of 5 authors with mixes the old list was null for 4). Either
// kind's episodes come from MixVideos (#1655).
func (c *Client) CreatorMixes(secUID string) Pager[Drama] {
	moved, old := c.creatorSeries(secUID, "&read_new_mix=true"), c.oldMixes(secUID)
	return func() ([]Drama, error) {
		mixes, err := moved()
		if err != nil {
			return nil, err
		}
		if len(mixes) == 0 {
			return old()
		}
		for i := range mixes {
			// total_episode is only how many there are so far.
			mixes[i].Kind, mixes[i].Total, mixes[i].Finished = DramaKindMix, 0, false
		}
		return mixes, nil
	}
}

// oldMixes pages through the mixes still in /aweme/v1/web/mix/list/.
func (c *Client) oldMixes(secUID string) Pager[Drama] {
	var cursor int64
	seen := map[string]bool{}
	return pager(func() ([]Drama, bool, error) {
		var r struct {
			status
			Cursor  int64  `json:"cursor"`
			HasMore flexID `json:"has_more"`
			List    []struct {
				ID     flexID         `json:"mix_id"`
				Name   string         `json:"mix_name"`
				Desc   string         `json:"desc"`
				Intro  string         `json:"intro"`
				Cover  addr           `json:"cover_url"`
				Author rawDramaAuthor `json:"author"`
				Statis struct {
					Updated    int   `json:"updated_to_episode"`
					Total      int   `json:"total_episode"`
					VideoCount int   `json:"video_count"`
					Plays      int64 `json:"play_vv"`
					PlayCnt    int64 `json:"play_cnt"`
				} `json:"statis"`
				Total int `json:"total_episode"`
			} `json:"mix_infos"`
		}
		if err := c.getJSONOrPage("/aweme/v1/web/mix/list/", fmt.Sprintf("sec_user_id=%s&cursor=%d&count=20", url.QueryEscape(secUID), cursor), &r); err != nil {
			return nil, false, err
		}
		var out []Drama
		for _, m := range r.List {
			id := strings.TrimSpace(string(m.ID))
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			out = append(out, Drama{ID: id, Kind: DramaKindMix, Title: strings.TrimSpace(m.Name), Desc: strings.TrimSpace(firstNonEmpty(m.Desc, m.Intro)),
				Cover: m.Cover.first(), Author: m.Author.Nickname, AuthorID: m.Author.SecUID, Updated: max(m.Statis.Updated, m.Statis.VideoCount), Total: max(m.Total, m.Statis.Total), Plays: max(m.Statis.Plays, m.Statis.PlayCnt)})
		}
		more := isDouyinHasMore(r.HasMore) && r.Cursor != cursor && r.Cursor != 0 && len(r.List) > 0
		cursor = r.Cursor
		return out, more, nil
	})
}

// CreatorDramas pages through a creator's short dramas, falling back to mixes when official series are empty.
func (c *Client) CreatorDramas(secUID string) Pager[Drama] {
	series := c.CreatorSeries(secUID)
	var mixes Pager[Drama]
	checked := false
	return func() ([]Drama, error) {
		if mixes != nil {
			return mixes()
		}
		items, err := series()
		if err != nil {
			return nil, err
		}
		if !checked {
			checked = true
			if len(items) == 0 {
				mixes = c.CreatorMixes(secUID)
				return mixes()
			}
		}
		return items, nil
	}
}

// SeriesVideos pages through a short drama's episodes from episode 1.
func (c *Client) SeriesVideos(seriesID string) Pager[Video] { return c.SeriesVideosFrom(seriesID, 0) }

// SeriesVideosFrom pages through a short drama's episodes from cursor.
func (c *Client) SeriesVideosFrom(seriesID string, cursor int64) Pager[Video] {
	cursor = max(cursor, 0)
	return pager(func() ([]Video, bool, error) {
		var r struct {
			awemeList
			Cursor  int64  `json:"cursor"`
			HasMore flexID `json:"has_more"`
		}
		q := fmt.Sprintf("series_id=%s&cursor=%d&count=20", url.QueryEscape(seriesID), cursor)
		if err := c.getJSONOrPage("/aweme/v1/web/series/aweme/", q, &r); err != nil {
			return nil, false, err
		}
		vs := videos(r.List)
		for i := range vs {
			if vs[i].Mix.ID == "" {
				vs[i].Mix.ID = seriesID
			}
			vs[i].Mix.IsSeries = true
		}
		more := isDouyinHasMore(r.HasMore) && r.Cursor > cursor && len(r.List) > 0
		cursor = r.Cursor
		return vs, more, nil
	})
}

// DramaEpisodes pages through d's playable episodes with episode metadata backfilled.
func (c *Client) DramaEpisodes(d Drama) Pager[Video] {
	isSeries := d.Kind != DramaKindMix
	base := c.MixVideos(d.ID)
	if isSeries {
		base = c.SeriesVideos(d.ID)
	}
	epNo := 0
	return func() ([]Video, error) {
		vs, err := base()
		if err != nil {
			return nil, err
		}
		for i := range vs {
			epNo++
			m := &vs[i].Mix
			m.ID, m.Name, m.IsSeries = firstNonEmpty(m.ID, d.ID), firstNonEmpty(m.Name, d.Title), isSeries
			if m.Episode == 0 {
				m.Episode = epNo
			}
			if m.Updated == 0 {
				m.Updated = max(d.Updated, d.Total)
			}
		}
		return vs, nil
	}
}

// DramaFromCollectedMix converts a saved CollectedMix into a Drama card.
func DramaFromCollectedMix(m CollectedMix) Drama {
	return Drama{ID: m.ID, Kind: DramaKindMix, Title: m.Name, Cover: m.Cover, Author: m.Author, AuthorID: m.AuthorID, Updated: m.Updated, Total: m.Total}
}
