package core

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"douyin/internal/atomicfile"
	"douyin/internal/hg"
)

const (
	// hgUpdateBudget bounds one 检查更新. A shelf too long for it carries on at
	// the next, the dramas checked longest ago first.
	hgUpdateBudget = 25 * time.Second
	hgUpdateBatch  = 10 // series in one request, as the desktop's
	hgUpdateLoads  = 4  // season lists read at once; each takes about a second
)

// hgUpdate is what 检查更新 knows of a followed series, as the desktop's
// hgTrackSnapshot: the episodes and the later season the user has seen, and
// the newest there are (#1578).
type hgUpdate struct {
	Seen       int       `json:"seen"`
	Latest     int       `json:"latest"`
	NewSeason  string    `json:"newSeason,omitempty"`
	NewLabel   string    `json:"newLabel,omitempty"` // of NewSeason, 第20季
	SeenSeason string    `json:"seenSeason,omitempty"`
	CheckedAt  time.Time `json:"checkedAt"`
}

func (u hgUpdate) hasNewSeason() bool { return u.NewSeason != u.SeenSeason }

func (u hgUpdate) badge() string {
	switch {
	case u.hasNewSeason():
		return "有新季"
	case u.Latest > u.Seen:
		return fmt.Sprintf("更新至%d集", u.Latest)
	}
	return ""
}

func hgUpdatesFile(profileDir string) string {
	return filepath.Join(profileDir, "hongguo-updates.json")
}

func loadHGUpdates(profileDir string) map[string]hgUpdate {
	updates := map[string]hgUpdate{}
	if data, err := os.ReadFile(hgUpdatesFile(profileDir)); err == nil {
		_ = json.Unmarshal(data, &updates)
	}
	return updates
}

// saveUpdatesLocked is called with h.mu held.
func (h *hongguoMode) saveUpdatesLocked() {
	if h.dataDir == "" {
		return
	}
	if data, err := json.Marshal(h.updates); err == nil {
		_ = atomicfile.Write(hgUpdatesFile(h.dataDir), data, 0o600)
	}
}

// updateBadge is what a card of the series ids, a drama's seasons, says of
// them: a new season before new episodes.
func (h *hongguoMode) updateBadge(ids ...string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	badge := ""
	for _, id := range ids {
		u := h.updates[id]
		if u.hasNewSeason() {
			return u.badge()
		}
		badge = cmp.Or(badge, u.badge())
	}
	return badge
}

func (h *hongguoMode) updateSeriesID(ids ...string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, id := range ids {
		u := h.updates[id]
		if u.NewSeason != "" && u.hasNewSeason() {
			return u.NewSeason
		}
	}
	return ""
}

// laterSeasonLabel is the newest season out of g's drama, 第20季, when that is
// after every one followed or watched, else "". Unlike 有新季 it stays once the
// user has opened the drama (#1920).
func (h *hongguoMode) laterSeasonLabel(g hgCoreSeasonGroup[hgMergedFav]) string {
	have, label := 0, ""
	known := map[string]bool{}
	for _, m := range g.Members {
		known[m.Item.entry.SeriesID] = true
		have = max(have, hgCoreParseSeasonInfo(m.Item.entry.Title, "", "").seasonNum)
	}
	for _, m := range g.Members {
		h.mu.Lock()
		u := h.updates[m.Item.entry.SeriesID]
		h.mu.Unlock()
		if u.NewSeason == "" || known[u.NewSeason] {
			continue
		}
		if watched, _ := h.hist.Get(u.NewSeason); watched.EpisodeIndex > 0 {
			continue
		}
		if n, _ := hgCoreParseSeasonLabel(u.NewLabel); n > have {
			have, label = n, u.NewLabel
		}
	}
	return label
}

// seenUpdate records that the user opened series id, now of the given
// episodes: its updates are seen, and its drama's new season for every season
// followed, as they share a card.
func (h *hongguoMode) seenUpdate(id string, episodes int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	changed := false
	season := h.updates[id].NewSeason
	for key, u := range h.updates {
		before := u
		if key == id {
			u.Seen, u.Latest = episodes, episodes
		}
		if u.NewSeason == id || u.NewSeason == season {
			u.SeenSeason = u.NewSeason
		}
		if u != before {
			h.updates[key], changed = u, true
		}
	}
	if changed {
		h.saveUpdatesLocked()
	}
}

type hgUpdatesResult struct {
	Checked int `json:"checked"`
	Updated int `json:"updated"` // dramas with an update the user has not seen
	// Producers is how many 出品方 followed put out dramas the user has not seen.
	Producers int `json:"producers"`
}

// CheckUpdates asks Hongguo for what is new of every drama and 出品方 followed.
func (h *hongguoMode) CheckUpdates(ctx context.Context) (hgUpdatesResult, error) {
	var wg sync.WaitGroup
	var producers int
	wg.Go(func() { producers = h.checkProducers(ctx) })
	out, err := h.checkDramas(ctx)
	wg.Wait()
	out.Producers = producers
	return out, err
}

// checkDramas asks for the episodes and seasons of every drama followed.
func (h *hongguoMode) checkDramas(ctx context.Context) (hgUpdatesResult, error) {
	cards, _, err := h.trackFavorites(ctx, h.signedIn(), "")
	if err != nil {
		return hgUpdatesResult{}, hgError(err)
	}
	known := make(map[string]int, len(cards)) // the episodes each had
	var ids []string
	for _, c := range cards {
		if c.Extra["resumeSeason"] == true { // watched, not followed
			continue
		}
		known[c.ID] = c.TotalEpisodes
		ids = append(ids, c.ID)
	}
	h.mu.Lock()
	slices.SortStableFunc(ids, func(a, b string) int { return h.updates[a].CheckedAt.Compare(h.updates[b].CheckedAt) })
	h.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, hgUpdateBudget)
	defer cancel()
	var out hgUpdatesResult
	for batch := range slices.Chunk(ids, hgUpdateBatch) {
		series, err := h.svc.GetSeriesBatch(ctx, batch)
		if err != nil {
			if out.Checked == 0 {
				return out, hgError(err)
			}
			break
		}
		later := make([]hg.Season, len(series))
		var wg sync.WaitGroup
		for worker := range hgUpdateLoads {
			wg.Go(func() {
				for i := worker; i < len(series); i += hgUpdateLoads {
					if s := series[i]; s.MultiSeason || hgCoreAlbumKey(s.AlbumID) != "" {
						seasons, _ := safeHGSeasons(ctx, h.svc, s.ID)
						h.cacheSeasons(s.ID, seasons)
						later[i], _ = hg.NewestSeasonAfter(seasons, s.ID, hgSeasonPlayable)
					}
				}
			})
		}
		wg.Wait()
		for i, s := range series {
			h.noteUpdate(s, later[i], known)
			h.hist.SetListedEpisodes(s.ID, s.EpisodeCount)
		}
		out.Checked += len(series)
	}
	// What opens next lists the new episodes.
	h.series.clear()
	h.episodes.clear()

	h.mu.Lock()
	defer h.mu.Unlock()
	h.saveUpdatesLocked()
	dramas := map[string]bool{} // one new season is one update, however many seasons are followed
	for _, id := range ids {
		if u := h.updates[id]; u.hasNewSeason() {
			dramas[u.NewSeason] = true
		} else if u.badge() != "" {
			dramas[id] = true
		}
	}
	out.Updated = len(dramas)
	return out, nil
}

// noteUpdate keeps what a check found of s. The first one compares with the
// episodes known until then; with none known, all there is counts as seen.
func (h *hongguoMode) noteUpdate(s hg.Series, next hg.Season, known map[string]int) {
	later := strings.TrimSpace(next.SeriesID)
	progress, _ := h.hist.Get(later)
	_, followed := known[later]
	h.mu.Lock()
	defer h.mu.Unlock()
	u, checked := h.updates[s.ID]
	if !checked {
		u.Seen = known[s.ID]
	}
	fresh := u.Seen == 0
	if fresh {
		u.Seen = s.EpisodeCount
	}
	if s.EpisodeCount > 0 {
		u.Latest = s.EpisodeCount
		u.Seen = min(u.Seen, u.Latest)
	}
	if later != "" {
		u.NewSeason = later
		p := hgCoreParseSeasonInfo(next.Title, next.Label, "")
		u.NewLabel = hgCoreFormatSeasonLabel(p.seasonNum, p.seasonUnit)
		if fresh || followed || progress.EpisodeIndex > 0 {
			u.SeenSeason = later
		}
	}
	u.CheckedAt = time.Now()
	h.updates[s.ID] = u
}

func (c *Core) hgCheckUpdates(r *http.Request) (any, error) {
	h, err := c.hongguo()
	if err != nil {
		return nil, err
	}
	return h.CheckUpdates(r.Context())
}
