package app

import (
	"douyin/internal/bili"
	"douyin/internal/hg"
	"douyin/internal/yt"

	"github.com/egoist/mygo/ui"
)

// Refresh history keeps the list state that a refresh replaced. It is attached
// to the page, so classic mode and each browser tab naturally use the same
// history without serializing live player state.

// stashRefreshSnapshot takes p's list for the refresh history and releases its
// slots, as any list that stops showing: the video playing stops, and its
// place is kept to play on from once the list comes back (#1220).
func (a *app) stashRefreshSnapshot(p *page) pageRefreshSnapshot {
	for _, s := range p.list {
		a.release(s)
	}
	return pageRefreshSnapshot{
		list:         p.list,
		next:         p.next,
		idx:          p.idx,
		gridList:     p.gridList,
		playing:      p.playing,
		done:         p.done,
		msg:          p.msg,
		loadedAt:     p.loadedAt,
		emptyBatches: p.emptyBatches,
		skipRun:      p.skipRun,
		paused:       p.paused,
	}
}

func (a *app) pushRefreshSnapshot(p *page) {
	if p == nil || !a.refreshSavesProgress || len(p.list) == 0 {
		return
	}
	p.refreshBack = append(p.refreshBack, a.stashRefreshSnapshot(p))
	p.refreshForward = nil
	if len(p.refreshBack) > maxRefreshSnapshots {
		p.refreshBack = p.refreshBack[1:]
	}
}

func (a *app) restoreRefreshSnapshot(p *page, snapshot pageRefreshSnapshot) {
	p.list = snapshot.list
	p.next = snapshot.next
	p.idx = snapshot.idx
	p.gridList = snapshot.gridList
	p.playing = snapshot.playing
	p.done = snapshot.done
	p.msg = snapshot.msg
	p.loadedAt = snapshot.loadedAt
	p.emptyBatches = snapshot.emptyBatches
	p.skipRun = snapshot.skipRun
	p.paused = snapshot.paused
}

func (a *app) refreshHistoryPage() *page {
	if !a.isShortVideo() || len(a.pages) == 0 {
		return nil
	}
	p := a.cur()
	if p == nil || (p.grid && p.playing) || len(p.refreshBack) == 0 {
		return nil
	}
	return p
}

func (a *app) refreshHistoryGoBack() bool {
	p := a.refreshHistoryPage()
	if p == nil {
		return false
	}
	current := a.stashRefreshSnapshot(p)
	last := len(p.refreshBack) - 1
	restored := p.refreshBack[last]
	p.refreshBack = p.refreshBack[:last]
	p.refreshForward = append(p.refreshForward, current)
	a.restoreRefreshSnapshot(p, restored)
	a.sheet = nil
	a.paused = p.paused
	a.fill()
	a.redraw()
	return true
}

func (a *app) refreshHistoryGoForward() bool {
	if !a.isShortVideo() || len(a.pages) == 0 {
		return false
	}
	p := a.cur()
	if p == nil || (p.grid && p.playing) || len(p.refreshForward) == 0 {
		return false
	}
	current := a.stashRefreshSnapshot(p)
	last := len(p.refreshForward) - 1
	restored := p.refreshForward[last]
	p.refreshForward = p.refreshForward[:last]
	p.refreshBack = append(p.refreshBack, current)
	if len(p.refreshBack) > maxRefreshSnapshots {
		p.refreshBack = p.refreshBack[1:]
	}
	a.restoreRefreshSnapshot(p, restored)
	a.sheet = nil
	a.paused = p.paused
	a.fill()
	a.redraw()
	return true
}

func (a *app) clearRefreshHistories() {
	clear := func(p *page) {
		if p != nil {
			p.refreshBack, p.refreshForward = nil, nil
		}
	}
	for _, p := range a.pages {
		clear(p)
	}
	for root, stack := range a.stacks {
		clear(root)
		for _, p := range stack {
			clear(p)
		}
	}
	seenBili := map[*biliApp]bool{}
	seenYT := map[*ytApp]bool{}
	seenHG := map[*hgApp]bool{}
	clearBili := func(b *biliApp) {
		if b != nil && !seenBili[b] {
			seenBili[b] = true
			b.refreshBack, b.refreshForward = nil, nil
		}
	}
	clearYT := func(y *ytApp) {
		if y != nil && !seenYT[y] {
			seenYT[y] = true
			y.refreshBack, y.refreshForward = nil, nil
		}
	}
	clearHG := func(h *hgApp) {
		if h != nil && !seenHG[h] {
			seenHG[h] = true
			h.refreshBack, h.refreshForward = nil, nil
		}
	}
	clearBili(a.bili)
	clearYT(a.yt)
	clearHG(a.hg)
	for _, t := range a.browser.tabs {
		if t == nil {
			continue
		}
		if t.short != nil {
			for _, p := range t.short.pages {
				clear(p)
			}
			for root, stack := range t.short.stacks {
				clear(root)
				for _, p := range stack {
					clear(p)
				}
			}
		}
		clearBili(t.bili)
		clearYT(t.yt)
		clearHG(t.hg)
	}
}

type biliRefreshSnapshot struct {
	root          biliRootKind
	partitionID   int
	rankRID       int
	list          *biliVideoList
	dynamic       *biliDynamicState
	pgcType       int
	pgcFollowList int
	pgc           *biliPGCList
}

type ytRefreshSnapshot struct {
	root       ytRootKind
	exploreIdx int
	mineTab    int
	subsFilter ytSubsFilter
	list       *ytVideoList
}

func cloneBiliVideoList(src *biliVideoList) *biliVideoList {
	if src == nil {
		return nil
	}
	copy := *src
	copy.items = append([]bili.Video(nil), src.items...)
	copy.seen = map[string]bool{}
	for key, value := range src.seen {
		copy.seen[key] = value
	}
	return &copy
}

func cloneBiliPGCList(src *biliPGCList) *biliPGCList {
	if src == nil {
		return nil
	}
	copy := *src
	copy.conditions = append([]bili.PGCFilterGroup(nil), src.conditions...)
	for i := range copy.conditions {
		copy.conditions[i].Options = append([]bili.PGCFilterOption(nil), src.conditions[i].Options...)
	}
	copy.items = append([]bili.PGCSeason(nil), src.items...)
	copy.seen = map[int64]bool{}
	for key, value := range src.seen {
		copy.seen[key] = value
	}
	return &copy
}

func cloneBiliDynamicState(src *biliDynamicState) *biliDynamicState {
	if src == nil {
		return nil
	}
	copy := *src
	copy.items = append([]bili.Video(nil), src.items...)
	copy.seen = map[string]bool{}
	for key, value := range src.seen {
		copy.seen[key] = value
	}
	copy.vl = cloneBiliVideoList(src.vl)
	copy.ups = append([]bili.DynamicUp(nil), src.ups...)
	return &copy
}

func cloneYTVideoList(src *ytVideoList) *ytVideoList {
	if src == nil {
		return nil
	}
	copy := *src
	copy.items = append([]yt.Video(nil), src.items...)
	copy.seen = map[string]bool{}
	for key, value := range src.seen {
		copy.seen[key] = value
	}
	return &copy
}

func (a *app) biliRefreshList(b *biliApp) *biliVideoList {
	if b == nil {
		return nil
	}
	switch b.root {
	case biliRootHome:
		return b.homeList(b.partitionID)
	case biliRootPopular:
		return b.popular
	case biliRootRank:
		return b.rankList(b.rankRID)
	case biliRootDynamic:
		if b.dynamic == nil {
			return nil
		}
		return b.dynamic.videoList()
	default:
		return nil
	}
}

func (a *app) captureBiliRefreshSnapshot(b *biliApp) (biliRefreshSnapshot, bool) {
	if b == nil || b.top() != nil {
		return biliRefreshSnapshot{}, false
	}
	snapshot := biliRefreshSnapshot{
		root: b.root, partitionID: b.partitionID, rankRID: b.rankRID,
		dynamic: cloneBiliDynamicState(b.dynamic),
		pgcType: b.pgcType, pgcFollowList: b.pgcFollowList,
	}
	switch b.root {
	case biliRootHome, biliRootPopular, biliRootRank, biliRootDynamic:
		snapshot.list = cloneBiliVideoList(a.biliRefreshList(b))
	case biliRootPGC:
		snapshot.pgc = cloneBiliPGCList(b.pgcActiveList())
	default:
		return biliRefreshSnapshot{}, false
	}
	if snapshot.list == nil && snapshot.pgc == nil {
		return biliRefreshSnapshot{}, false
	}
	return snapshot, true
}

func (a *app) pushBiliRefreshSnapshot(b *biliApp) {
	if !a.refreshSavesProgress {
		return
	}
	snapshot, ok := a.captureBiliRefreshSnapshot(b)
	if !ok {
		return
	}
	b.refreshBack = append(b.refreshBack, snapshot)
	b.refreshForward = nil
	if len(b.refreshBack) > maxRefreshSnapshots {
		b.refreshBack = b.refreshBack[1:]
	}
}

func (a *app) setBiliRefreshSnapshot(b *biliApp, snapshot biliRefreshSnapshot) {
	if b == nil {
		return
	}
	b.root, b.partitionID, b.rankRID = snapshot.root, snapshot.partitionID, snapshot.rankRID
	b.pgcType, b.pgcFollowList = snapshot.pgcType, snapshot.pgcFollowList
	if snapshot.dynamic != nil {
		b.dynamic = cloneBiliDynamicState(snapshot.dynamic)
	}
	if snapshot.pgc != nil {
		if b.pgcType == biliPGCMine {
			if b.pgcFollows == nil {
				b.pgcFollows = map[int]*biliPGCList{}
			}
			b.pgcFollows[b.pgcFollowList] = cloneBiliPGCList(snapshot.pgc)
		} else {
			if b.pgcLists == nil {
				b.pgcLists = map[int]*biliPGCList{}
			}
			b.pgcLists[max(1, b.pgcType)] = cloneBiliPGCList(snapshot.pgc)
		}
		return
	}
	switch snapshot.root {
	case biliRootHome:
		if b.homeLists == nil {
			b.homeLists = map[int]*biliVideoList{}
		}
		b.homeLists[snapshot.partitionID] = cloneBiliVideoList(snapshot.list)
	case biliRootPopular:
		b.popular = cloneBiliVideoList(snapshot.list)
	case biliRootRank:
		if b.rankLists == nil {
			b.rankLists = map[int]*biliVideoList{}
		}
		b.rankLists[b.rankRID] = cloneBiliVideoList(snapshot.list)
	}
}

func (a *app) biliRefreshHistoryGoBack() bool {
	b := a.bili
	if !a.refreshSavesProgress || b == nil || b.top() != nil || len(b.refreshBack) == 0 {
		return false
	}
	current, currentOK := a.captureBiliRefreshSnapshot(b)
	last := len(b.refreshBack) - 1
	restored := b.refreshBack[last]
	b.refreshBack = b.refreshBack[:last]
	if currentOK {
		b.refreshForward = append(b.refreshForward, current)
	}
	a.setBiliRefreshSnapshot(b, restored)
	a.biliEnsureActiveLoaded()
	a.redraw()
	return true
}

func (a *app) biliRefreshHistoryGoForward() bool {
	b := a.bili
	if !a.refreshSavesProgress || b == nil || b.top() != nil || len(b.refreshForward) == 0 {
		return false
	}
	current, currentOK := a.captureBiliRefreshSnapshot(b)
	last := len(b.refreshForward) - 1
	restored := b.refreshForward[last]
	b.refreshForward = b.refreshForward[:last]
	if currentOK {
		b.refreshBack = append(b.refreshBack, current)
	}
	if len(b.refreshBack) > maxRefreshSnapshots {
		b.refreshBack = b.refreshBack[1:]
	}
	a.setBiliRefreshSnapshot(b, restored)
	a.biliEnsureActiveLoaded()
	a.redraw()
	return true
}

func (a *app) ytRefreshList(y *ytApp) *ytVideoList {
	if y == nil || y.top() != nil {
		return nil
	}
	return y.activeList()
}

func (a *app) pushYTRefreshSnapshot(y *ytApp) {
	list := a.ytRefreshList(y)
	if list == nil || !a.refreshSavesProgress {
		return
	}
	y.refreshBack = append(y.refreshBack, ytRefreshSnapshot{
		root: y.root, exploreIdx: y.exploreIdx, mineTab: y.mineTab,
		subsFilter: cloneYTSubsFilter(y.subsFilter), list: cloneYTVideoList(list),
	})
	y.refreshForward = nil
	if len(y.refreshBack) > maxRefreshSnapshots {
		y.refreshBack = y.refreshBack[1:]
	}
}

func cloneYTSubsFilter(src ytSubsFilter) ytSubsFilter {
	copy := src
	copy.channels = append([]yt.SubChannel(nil), src.channels...)
	copy.tabs = append([]yt.ChannelTab(nil), src.tabs...)
	return copy
}

func (a *app) setYTRefreshSnapshot(y *ytApp, snapshot ytRefreshSnapshot) {
	if y == nil || snapshot.list == nil {
		return
	}
	y.root, y.exploreIdx, y.mineTab = snapshot.root, snapshot.exploreIdx, snapshot.mineTab
	y.subsFilter = cloneYTSubsFilter(snapshot.subsFilter)
	current := y.activeList()
	if current == nil {
		return
	}
	*current = *cloneYTVideoList(snapshot.list)
}

func (a *app) ytRefreshHistoryGoBack() bool {
	y := a.yt
	if !a.refreshSavesProgress || y == nil || y.top() != nil || len(y.refreshBack) == 0 {
		return false
	}
	current := a.ytRefreshList(y)
	last := len(y.refreshBack) - 1
	restored := y.refreshBack[last]
	y.refreshBack = y.refreshBack[:last]
	if current != nil {
		y.refreshForward = append(y.refreshForward, ytRefreshSnapshot{
			root: y.root, exploreIdx: y.exploreIdx, mineTab: y.mineTab,
			subsFilter: cloneYTSubsFilter(y.subsFilter), list: cloneYTVideoList(current),
		})
	}
	a.setYTRefreshSnapshot(y, restored)
	a.ytEnsureActiveLoaded()
	a.redraw()
	return true
}

func (a *app) ytRefreshHistoryGoForward() bool {
	y := a.yt
	if !a.refreshSavesProgress || y == nil || y.top() != nil || len(y.refreshForward) == 0 {
		return false
	}
	current := a.ytRefreshList(y)
	last := len(y.refreshForward) - 1
	restored := y.refreshForward[last]
	y.refreshForward = y.refreshForward[:last]
	if current != nil {
		y.refreshBack = append(y.refreshBack, ytRefreshSnapshot{
			root: y.root, exploreIdx: y.exploreIdx, mineTab: y.mineTab,
			subsFilter: cloneYTSubsFilter(y.subsFilter), list: cloneYTVideoList(current),
		})
	}
	a.setYTRefreshSnapshot(y, restored)
	a.ytEnsureActiveLoaded()
	a.redraw()
	return true
}

type hgRefreshSnapshot struct {
	root        hgRootKind
	discChannel string
	orbit       hgOrbitState
	discover    *hgSeriesList

	rankContent string
	rankBoard   string
	rankItems   []hg.RankItem
	rankSeen    map[string]bool
	rankCursor  string
	rankHasMore bool
	rankLoaded  bool
	rankList    ui.ListState

	filterGenre  string
	filterResult *hgSeriesList
	newDate      string
	newResult    *hgSeriesList

	trackList          ui.ListState
	trackWaterfallList ui.ListState
	resWaterfallList   ui.ListState
}

func cloneHGSeriesList(src *hgSeriesList) *hgSeriesList {
	if src == nil {
		return nil
	}
	copy := *src
	copy.items = append([]hg.Series(nil), src.items...)
	copy.seen = map[string]bool{}
	for key, value := range src.seen {
		copy.seen[key] = value
	}
	copy.ahead = append([]hg.Series(nil), src.ahead...)
	return &copy
}

func captureHGRefreshSnapshot(h *hgApp) (hgRefreshSnapshot, bool) {
	if h == nil || h.top() != nil {
		return hgRefreshSnapshot{}, false
	}
	s := hgRefreshSnapshot{
		root:               h.root,
		discChannel:        h.discChannel,
		orbit:              h.orbit,
		rankContent:        h.rankContent,
		rankBoard:          h.rankBoard,
		rankItems:          append([]hg.RankItem(nil), h.rankItems...),
		rankSeen:           map[string]bool{},
		rankCursor:         h.rankCursor,
		rankHasMore:        h.rankHasMore,
		rankLoaded:         h.rankLoaded,
		rankList:           h.rankList,
		filterGenre:        h.filterGenre,
		filterResult:       cloneHGSeriesList(h.filterResult),
		newDate:            h.newDate,
		newResult:          cloneHGSeriesList(h.newResult),
		trackList:          h.trackList,
		trackWaterfallList: h.trackWaterfallList,
		resWaterfallList:   h.resWaterfallList,
	}
	for key, value := range h.rankSeen {
		s.rankSeen[key] = value
	}
	if h.root == hgRootDiscover {
		s.discover = cloneHGSeriesList(h.discoverList(h.discChannel))
	}
	return s, true
}

func (a *app) pushHGRefreshSnapshot(h *hgApp) {
	if !a.refreshSavesProgress {
		return
	}
	snapshot, ok := captureHGRefreshSnapshot(h)
	if !ok {
		return
	}
	h.refreshBack = append(h.refreshBack, snapshot)
	h.refreshForward = nil
	if len(h.refreshBack) > maxRefreshSnapshots {
		h.refreshBack = h.refreshBack[1:]
	}
}

func restoreHGRefreshSnapshot(h *hgApp, snapshot hgRefreshSnapshot) {
	if h == nil {
		return
	}
	h.root = snapshot.root
	h.discChannel = snapshot.discChannel
	h.orbit = snapshot.orbit
	h.rankContent = snapshot.rankContent
	h.rankBoard = snapshot.rankBoard
	h.rankItems = append([]hg.RankItem(nil), snapshot.rankItems...)
	h.rankSeen = map[string]bool{}
	for key, value := range snapshot.rankSeen {
		h.rankSeen[key] = value
	}
	h.rankCursor = snapshot.rankCursor
	h.rankHasMore = snapshot.rankHasMore
	h.rankLoaded = snapshot.rankLoaded
	h.rankList = snapshot.rankList
	h.filterGenre = snapshot.filterGenre
	h.filterResult = cloneHGSeriesList(snapshot.filterResult)
	h.newDate = snapshot.newDate
	h.newResult = cloneHGSeriesList(snapshot.newResult)
	h.trackList = snapshot.trackList
	h.trackWaterfallList = snapshot.trackWaterfallList
	h.resWaterfallList = snapshot.resWaterfallList
	if snapshot.discover != nil {
		if h.discPages == nil {
			h.discPages = map[string]*hgSeriesList{}
		}
		h.discPages[snapshot.discChannel] = cloneHGSeriesList(snapshot.discover)
	}
}

func (a *app) hgRefreshHistoryGoBack() bool {
	h := a.hg
	if !a.refreshSavesProgress || h == nil || h.top() != nil || len(h.refreshBack) == 0 {
		return false
	}
	current, ok := captureHGRefreshSnapshot(h)
	if !ok {
		return false
	}
	last := len(h.refreshBack) - 1
	restored := h.refreshBack[last]
	h.refreshBack = h.refreshBack[:last]
	h.refreshForward = append(h.refreshForward, current)
	restoreHGRefreshSnapshot(h, restored)
	a.hgEnsureActiveLoaded()
	a.redraw()
	return true
}

func (a *app) hgRefreshHistoryGoForward() bool {
	h := a.hg
	if !a.refreshSavesProgress || h == nil || h.top() != nil || len(h.refreshForward) == 0 {
		return false
	}
	current, ok := captureHGRefreshSnapshot(h)
	if !ok {
		return false
	}
	last := len(h.refreshForward) - 1
	restored := h.refreshForward[last]
	h.refreshForward = h.refreshForward[:last]
	h.refreshBack = append(h.refreshBack, current)
	if len(h.refreshBack) > maxRefreshSnapshots {
		h.refreshBack = h.refreshBack[1:]
	}
	restoreHGRefreshSnapshot(h, restored)
	a.hgEnsureActiveLoaded()
	a.redraw()
	return true
}
