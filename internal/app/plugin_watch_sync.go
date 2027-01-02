package app

import (
	"context"
	"errors"
	"log"
	"time"

	"douyin/internal/hub"
	"douyin/internal/plugin"
)

// pluginWatchSyncEvery is how often at most a site is asked for the history of
// the account signed in.
const pluginWatchSyncEvery = 30 * time.Second

// pluginWatchSync is the last time p's site was asked, for the sign-in of
// authGen gen: another account is asked for at once.
type pluginWatchSync struct {
	asked  bool
	gen    int
	at     time.Time
	synced bool // the site does keep a history
}

// pluginSyncWatchHistory brings what the account watched on the site and on
// other devices into 继续观看 (#1951): on signing in, on opening the plugin
// signed in and on coming back to it.
func (a *app) pluginSyncWatchHistory(p *pluginApp) {
	if p == nil || p.inst == nil || p.hist == nil || !p.authInfo.SignedIn || !p.hasCap(plugin.CapPlayProgress) {
		return
	}
	lister, ok := p.inst.(plugin.WatchHistoryLister)
	if !ok {
		return
	}
	now, gen := a.clockNow(), p.authGen
	if s := p.watchSync; s.asked && s.gen == gen && now.Sub(s.at) < pluginWatchSyncEvery {
		return
	}
	p.watchSync.asked, p.watchSync.gen, p.watchSync.at = true, gen, now
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), pluginRequestTimeout)
		records, err := lister.WatchHistory(ctx)
		cancel()
		if err != nil {
			if !errors.Is(err, plugin.ErrUnsupported) {
				log.Printf("%s: watch history: %v", p.id, err)
			}
			return
		}
		a.post(func() {
			if !a.pluginAlive(p) || p.authGen != gen {
				return
			}
			p.watchSync.synced = true
			if p.hist.MergeCloud(a.pluginVisibleRecords(p, records)) {
				p.historyPage = 0
			}
		})
	}()
}

// pluginVisibleRecords drops the records deleted here since they were watched,
// and all of them under 无痕模式.
func (a *app) pluginVisibleRecords(p *pluginApp, records []plugin.WatchRecord) []plugin.WatchRecord {
	var out []plugin.WatchRecord
	for _, r := range records {
		it := hub.Item{Source: p.hubSource(), ID: r.Card.ID, WatchedAt: time.UnixMilli(r.WatchedAt)}
		if len(a.hub.Visible([]hub.Item{it})) > 0 {
			out = append(out, r)
		}
	}
	return out
}

// pluginForgetWatched removes a work from 继续观看. One whose site keeps a
// history too is noted as deleted, or the next sync would bring it back.
func (a *app) pluginForgetWatched(p *pluginApp, id string) {
	p.hist.Remove(id)
	if p.watchSync.synced {
		a.forgetHubItem(hub.Item{Source: p.hubSource(), ID: id})
	}
}
