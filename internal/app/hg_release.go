package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
)

const (
	hgReleaseBatch   = 10            // series one request asks about
	hgReleasePass    = 100           // series asked about before a pause
	hgReleaseRecheck = 6 * time.Hour // a series not known to be finished is asked about again
	hgReleaseRetry   = time.Minute   // after a failed request, or with more left to ask
)

// hgRelease is whether a series was still coming out, 连载中, or complete,
// 已完结, as its detail last said (#1595). Status is ReleaseUnknown for one
// that says neither, or that Hongguo no longer lists.
type hgRelease struct {
	Status hg.ReleaseStatus `json:"status,omitempty"`
	At     time.Time        `json:"at"`
}

// hgReleases keeps the status of the series 追剧 shows, followed or only
// watched. Neither the shelf nor the history has it, so hgLoadReleases asks
// for those not known.
type hgReleases struct {
	path string
	byID map[string]hgRelease
	busy bool
	next time.Time      // when to look again for series to ask about
	seen hgTrackVersion // the lists last looked through
}

func loadHGReleases(dir string) hgReleases {
	r := hgReleases{byID: map[string]hgRelease{}}
	if dir == "" {
		return r
	}
	r.path = filepath.Join(dir, "hg-release-status.json")
	if data, err := os.ReadFile(r.path); err == nil {
		if json.Unmarshal(data, &r.byID) != nil || r.byID == nil {
			r.byID = map[string]hgRelease{}
		}
	}
	return r
}

func (r *hgReleases) save() {
	if r.path != "" {
		writeJSONAtomic(r.path, r.byID)
	}
}

// hgSerialStatus is ReleaseOngoing or ReleaseFinished when s says so, else
// ReleaseUnknown. A detail without a status reads as ongoing, so one called
// 全N集 is not taken at that; a single video is neither.
func hgSerialStatus(s hg.Series) hg.ReleaseStatus {
	switch {
	case s.IsUpcoming() || s.ContentType == hg.ContentTypePUGC:
	case s.Finished || s.ReleaseStatus == hg.ReleaseFinished:
		return hg.ReleaseFinished
	case s.ReleaseStatus == hg.ReleaseOngoing && !strings.HasPrefix(s.StatusText, "全"):
		return hg.ReleaseOngoing
	}
	return hg.ReleaseUnknown
}

// noteReleases keeps what the details got say of ids, asked about at now.
func (h *hgApp) noteReleases(ids []string, got []hg.Series, now time.Time) {
	if h.releases.byID == nil {
		h.releases.byID = map[string]hgRelease{}
	}
	for _, id := range ids {
		h.releases.byID[id] = hgRelease{At: now}
	}
	for _, s := range got {
		if s.ID != "" {
			h.releases.byID[s.ID] = hgRelease{Status: hgSerialStatus(s), At: now}
		}
	}
	h.releases.save()
}

// releaseOf is id's status. Before it was kept, the update check kept only
// that a series was finished.
func (h *hgApp) releaseOf(id string) hg.ReleaseStatus {
	r, ok := h.releases.byID[id]
	if !ok && h.updates.byID[id].Finished {
		return hg.ReleaseFinished
	}
	return r.Status
}

// groupRelease is the status g's card shows: the series' own or, of several
// seasons, ongoing while one is, and finished once every season of the drama
// is here and is, with no other reserved.
func (h *hgApp) groupRelease(g hgSeasonGroup[hgTrackEntry]) hg.ReleaseStatus {
	status := hg.ReleaseFinished
	for _, m := range g.All {
		switch h.releaseOf(m.Item.SeriesID) {
		case hg.ReleaseOngoing:
			return hg.ReleaseOngoing
		case hg.ReleaseFinished:
		default:
			status = hg.ReleaseUnknown
		}
	}
	if g.MultiSeason() && (hgDramaTotals(g).Seasons > len(g.All) || hgNewSeasonReserved(g, h.trackCache.upcoming)) {
		return hg.ReleaseUnknown
	}
	return status
}

// hgLoadReleases asks for the status of the series of entries, those 追剧
// shows, that is not known or may have changed since.
func (a *app) hgLoadReleases(c *ui.Context, h *hgApp, lists ...[]hgTrackEntry) {
	r, now := &h.releases, c.Now()
	if h.svc == nil || r.busy || h.updates.busy {
		return
	}
	if r.seen == h.trackCache.watch && now.Before(r.next) {
		c.After(r.next.Sub(now))
		return
	}
	r.seen, r.next = h.trackCache.watch, now.Add(hgUpdateInterval)
	var ids []string
	asked := map[string]bool{}
	for _, e := range slices.Concat(lists...) {
		known, ok := r.byID[e.SeriesID]
		if e.SeriesID == "" || asked[e.SeriesID] || ok && (known.Status == hg.ReleaseFinished || now.Sub(known.At) < hgReleaseRecheck) {
			continue
		}
		if len(ids) == hgReleasePass {
			r.next = now.Add(hgReleaseRetry)
			break
		}
		asked[e.SeriesID] = true
		ids = append(ids, e.SeriesID)
	}
	c.After(r.next.Sub(now))
	if len(ids) == 0 {
		return
	}
	r.busy = true
	svc := h.svc
	go func() {
		var err error
		for chunk := range slices.Chunk(ids, hgReleaseBatch) {
			ctx, cancel := context.WithTimeout(context.Background(), hgRequestTimeout)
			var got []hg.Series
			got, err = svc.GetSeriesBatch(ctx, chunk)
			cancel()
			if err != nil {
				break
			}
			a.post(func() { h.noteReleases(chunk, got, now) })
		}
		a.post(func() {
			r.busy = false
			if err != nil {
				r.next = now.Add(hgReleaseRetry)
			}
		})
	}()
}

func hgReleaseLabel(status hg.ReleaseStatus) (string, ui.Color) {
	switch status { // in the colors of a novel's (fqDetailHero)
	case hg.ReleaseOngoing:
		return "连载中", pal.accent
	case hg.ReleaseFinished:
		return "已完结", tvOKColor
	}
	return "", ui.Color{}
}

func hgReleaseTag(c *ui.Context, status hg.ReleaseStatus) {
	if label, tone := hgReleaseLabel(status); label != "" {
		hgTag(c, label, tone)
	}
}

// hgReleaseCoverTag is hgReleaseTag over a cover.
func hgReleaseCoverTag(c *ui.Context, status hg.ReleaseStatus) {
	if label, tone := hgReleaseLabel(status); label != "" {
		ui.Row(c).Height(21).PaddingX(8).Radius(11).AlignItems(ui.Center).Background(tone.Alpha(0.92)).Label(tl(label)).Children(func() {
			ui.Text(c, tl(label)).FontSize(10.5).FontWeight(boldWeight(700)).TextColor(white).SingleLine()
		})
	}
}
