package hg

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	DefaultRelatedTimeout   = 4 * time.Second
	MaxVersionCandidates    = 8
	MinComicRecCount        = 6
	MaxComicRecCount        = 12
	RelatedHydrateBatchSize = 10
	comicDiscoverChannel    = "漫剧"
)

// AdaptationKind classifies how an entry in RelatedWorks.Adaptations connects
// to the active series.
type AdaptationKind uint8

const (
	AdaptationSeason    AdaptationKind = iota // Same-IP season from Seasons()
	AdaptationSameNovel                       // Same original Fanqie novel
	AdaptationSameTitle                       // Same normalized core title
)

// Adaptation represents one adaptation (including the current work itself) in
// the "原著 → 改编作品" checklist.
type Adaptation struct {
	Series      Series
	Kind        AdaptationKind
	SeasonLabel string
	Current     bool
}

// RelatedOptions configures optional enrichment behavior for ResolveRelated.
type RelatedOptions struct {
	// IncludeComicRecs gathers parallel same-genre motion-comic recommendations.
	IncludeComicRecs bool
	// AllowComicDiscover permits querying Discover("漫剧") when IncludeComicRecs
	// is true and comic candidates are still below MinComicRecCount.
	AllowComicDiscover bool
	// CachedComics supplies locally cached Discover("漫剧") entries to detect
	// comic membership and supplement recommendations without extra RPCs.
	CachedComics []Series
	// PreloadedSeasons avoids a redundant Seasons RPC when already loaded.
	PreloadedSeasons []Season
	// PreloadedRecommends avoids a redundant SeriesRecommend RPC when already loaded.
	PreloadedRecommends []Series
	// WithProducer finds the 出品方 of a series whose detail names none, with
	// one more search when its title is not what the adaptations are searched
	// by (#1651).
	WithProducer bool
	// Timeout bounds ResolveRelated when ctx has no shorter deadline.
	// Defaults to DefaultRelatedTimeout when <= 0.
	Timeout time.Duration
}

// RelatedWorks is the unified aggregation result shared by Android TV
// (internal/core) and Desktop (internal/app).
type RelatedWorks struct {
	Novel       *RelatedNovel
	Seasons     []Season
	Adaptations []Adaptation
	ComicRecs   []Series
	Recommends  []Series
	Producer    string
	ProducerID  string
}

// OtherAdaptations returns Adaptations excluding the current series.
func (r RelatedWorks) OtherAdaptations() []Adaptation {
	if len(r.Adaptations) == 0 {
		return nil
	}
	out := make([]Adaptation, 0, len(r.Adaptations))
	for _, a := range r.Adaptations {
		if !a.Current {
			out = append(out, a)
		}
	}
	return out
}

// HasAdaptationList reports whether there is a source novel or at least one
// sibling adaptation/season to present in the "原著 → 改编作品" mapping list.
func (r RelatedWorks) HasAdaptationList() bool {
	return r.Novel != nil || len(r.Adaptations) > 1
}

// Clone returns a deep copy safe for caching across page navigations.
func (r RelatedWorks) Clone() RelatedWorks {
	out := RelatedWorks{
		Novel:       cloneRelatedNovel(r.Novel),
		Seasons:     slices.Clone(r.Seasons),
		Adaptations: make([]Adaptation, len(r.Adaptations)),
		ComicRecs:   cloneSeriesSlice(r.ComicRecs),
		Recommends:  cloneSeriesSlice(r.Recommends),
		Producer:    r.Producer,
		ProducerID:  r.ProducerID,
	}
	for i, a := range r.Adaptations {
		a.Series = cloneSeries(a.Series)
		out.Adaptations[i] = a
	}
	return out
}

var (
	bracketTagRe  = regexp.MustCompile(`[\(（\[【][^\)）\]】]{1,20}[\)）\]】]`)
	seasonTailRe  = regexp.MustCompile(`(?s)\s*(第\s*[0-9一二三四五六七八九十百]+\s*[季部期]|[0-9]+)\s*$`)
	versionTailRe = regexp.MustCompile(`\s*(短剧版|漫剧版|动态漫版|动漫版|真人版|新版|旧版|完整版|精编版|特别篇|番外篇?)\s*$`)
)

// CoreTitle strips book quotes, parenthetical version tags, and trailing
// season markers so adaptations of the same story share one searchable title.
func CoreTitle(raw string) string {
	t := strings.TrimSpace(raw)
	if t == "" {
		return ""
	}
	t = strings.Trim(t, "《》\"'“”‘’")
	for {
		prev := t
		t = strings.TrimSpace(bracketTagRe.ReplaceAllString(t, ""))
		if loc := seasonTailRe.FindStringIndex(t); loc != nil && loc[0] > 0 {
			t = strings.TrimSpace(t[:loc[0]])
		}
		if loc := versionTailRe.FindStringIndex(t); loc != nil && loc[0] > 0 {
			t = strings.TrimSpace(t[:loc[0]])
		}
		t = strings.Trim(t, "《》\"'“”‘’-:：·— ")
		if t == prev {
			break
		}
	}
	return t
}

// NormTitleKey normalizes a series or novel title to lowercase letters and digits.
func NormTitleKey(raw string) string {
	core := CoreTitle(raw)
	var b strings.Builder
	for _, r := range core {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

// SameWorkMatch reports whether candTitle matches any normalized title key in wantKeys.
func SameWorkMatch(candTitle string, wantKeys []string) bool {
	ck := NormTitleKey(candTitle)
	if ck == "" {
		return false
	}
	cRunes := len([]rune(ck))
	for _, wk := range wantKeys {
		if wk == "" {
			continue
		}
		if ck == wk {
			return true
		}
		wRunes := len([]rune(wk))
		if min(cRunes, wRunes) >= 3 && (strings.Contains(ck, wk) || strings.Contains(wk, ck)) {
			return true
		}
	}
	return false
}

// HasComicKeyword reports whether raw mentions motion comic / animated drama terms.
func HasComicKeyword(raw string) bool {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return false
	}
	for _, kw := range []string{"漫剧", "动态漫", "动漫", "动画", "ai剧", "ai漫"} {
		if strings.Contains(s, kw) {
			return true
		}
	}
	return false
}

// IsMotionComic reports whether s is a motion comic / animated short drama.
func IsMotionComic(s Series) bool {
	if s.ContentType == ContentTypeMotionComic {
		return true
	}
	if HasComicKeyword(s.Category) || HasComicKeyword(s.Title) {
		return true
	}
	for _, tag := range s.Tags {
		if HasComicKeyword(tag) {
			return true
		}
	}
	return false
}

// AdaptationFormatLabel returns the display format badge ("漫剧" vs "真人短剧").
func AdaptationFormatLabel(s Series) string {
	if IsMotionComic(s) {
		return "漫剧"
	}
	return "真人短剧"
}

// MergeRelatedSeries overlays hydrated batch detail fields onto base.
func MergeRelatedSeries(base, detail Series) Series {
	out := base
	if detail.Title != "" {
		out.Title = detail.Title
	}
	if detail.CoverURL != "" {
		out.CoverURL = detail.CoverURL
	}
	if detail.Abstract != "" {
		out.Abstract = detail.Abstract
	}
	if detail.Score != "" {
		out.Score = detail.Score
	}
	if detail.EpisodeCount > 0 {
		out.EpisodeCount = detail.EpisodeCount
	}
	if detail.StatusText != "" {
		out.StatusText = detail.StatusText
	}
	if detail.ReleaseStatus != ReleaseUnknown {
		out.ReleaseStatus = detail.ReleaseStatus
	}
	if detail.Category != "" {
		out.Category = detail.Category
	}
	if detail.ContentType != 0 {
		out.ContentType = detail.ContentType
	}
	if detail.FollowCount > 0 {
		out.FollowCount = detail.FollowCount
	}
	if detail.Author != "" {
		out.Author = detail.Author
	}
	if detail.AuthorID != "" {
		out.AuthorID = detail.AuthorID
	}
	if len(detail.Actors) > 0 {
		out.Actors = slices.Clone(detail.Actors)
	}
	if len(detail.Tags) > 0 {
		out.Tags = slices.Clone(detail.Tags)
	}
	if detail.RelatedNovel != nil {
		out.RelatedNovel = cloneRelatedNovel(detail.RelatedNovel)
	}
	return out
}

// mergeSeriesMetaMissing fills only missing display fields on base from detail.
func mergeSeriesMetaMissing(base, detail Series) Series {
	out := base
	if out.Title == "" && detail.Title != "" {
		out.Title = detail.Title
	}
	if out.CoverURL == "" && detail.CoverURL != "" {
		out.CoverURL = detail.CoverURL
	}
	if out.Score == "" && detail.Score != "" {
		out.Score = detail.Score
	}
	if out.EpisodeCount == 0 && detail.EpisodeCount > 0 {
		out.EpisodeCount = detail.EpisodeCount
	}
	if out.ReleaseStatus == ReleaseUnknown && detail.ReleaseStatus != ReleaseUnknown {
		out.ReleaseStatus = detail.ReleaseStatus
	}
	if out.StatusText == "" && detail.StatusText != "" {
		out.StatusText = detail.StatusText
	}
	if out.Category == "" && detail.Category != "" {
		out.Category = detail.Category
	}
	if out.ContentType == 0 && detail.ContentType != 0 {
		out.ContentType = detail.ContentType
	}
	if out.Author == "" && detail.Author != "" {
		out.Author = detail.Author
	}
	if out.AuthorID == "" && detail.AuthorID != "" {
		out.AuthorID = detail.AuthorID
	}
	if len(out.Actors) == 0 && len(detail.Actors) > 0 {
		out.Actors = slices.Clone(detail.Actors)
	}
	if len(out.Tags) == 0 && len(detail.Tags) > 0 {
		out.Tags = slices.Clone(detail.Tags)
	}
	if out.RelatedNovel == nil && detail.RelatedNovel != nil {
		out.RelatedNovel = cloneRelatedNovel(detail.RelatedNovel)
	}
	return out
}

// safeOptional calls an optional enrichment RPC and swallows nil-interface
// panics from minimal test fakes that embed Service without every method.
func safeOptional[T any](fn func() (T, error)) (val T, err error) {
	defer func() {
		if recover() != nil {
			var zero T
			val, err = zero, nil
		}
	}()
	return fn()
}

// ResolveRelated aggregates the source novel, all adaptations of the same story
// (multi-season + same-novel/same-title hydrated via GetSeriesBatch), optional
// same-genre motion comic recommendations, and general recommendations.
// Individual RPC failures degrade gracefully and never return an error.
func ResolveRelated(ctx context.Context, svc Service, s Series, opts RelatedOptions) RelatedWorks {
	if svc == nil || s.ID == "" {
		return RelatedWorks{}
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = DefaultRelatedTimeout
	}
	rctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var (
		novelBookID   string
		novelTitleKey string
		searchQuery   string
		matchKeys     []string
	)
	novel := cloneRelatedNovel(s.RelatedNovel)
	if !novelHasIdentity(novel) {
		novel = nil
	}
	if novel != nil {
		novelBookID = strings.TrimSpace(novel.BookID)
		for _, nt := range []string{novel.ShortTitle, novel.Title} {
			if c := CoreTitle(nt); len([]rune(c)) >= 2 {
				if searchQuery == "" {
					searchQuery = c
				}
				if k := NormTitleKey(c); k != "" && !slices.Contains(matchKeys, k) {
					if novelTitleKey == "" {
						novelTitleKey = k
					}
					matchKeys = append(matchKeys, k)
				}
			}
		}
	}
	if core := CoreTitle(s.Title); len([]rune(core)) >= 2 {
		if searchQuery == "" {
			searchQuery = core
		}
		if k := NormTitleKey(core); k != "" && !slices.Contains(matchKeys, k) {
			matchKeys = append(matchKeys, k)
		}
	}
	comicQuery := comicGenreKeyword(s, novel)

	var (
		sameIP          []string
		seasons         = slices.Clone(opts.PreloadedSeasons)
		recommends      = slices.Clone(opts.PreloadedRecommends)
		searchHits      []Series
		titleHits       []Series
		comicSearchHits []Series
		wg              sync.WaitGroup
	)

	wg.Add(1)
	go func() {
		defer wg.Done()
		if len(seasons) == 0 {
			if got, err := safeOptional(func() ([]Season, error) {
				return svc.Seasons(rctx, s.ID)
			}); err == nil {
				seasons = got
			}
		}
		// The same answer carries both, so this asks nothing more.
		sameIP, _ = safeOptional(func() ([]string, error) { return svc.SameIP(rctx, s.ID) })
	}()
	if len(recommends) == 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if got, err := safeOptional(func() ([]Series, error) {
				return svc.SeriesRecommend(rctx, s.ID)
			}); err == nil {
				recommends = got
			}
		}()
	}
	if searchQuery != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if page, err := safeOptional(func() (Page[Series], error) {
				return svc.Search(rctx, searchQuery, "", SearchAll)
			}); err == nil {
				searchHits = page.Items
			}
		}()
	}
	if opts.WithProducer && s.ProducerID == "" && s.Title != searchQuery {
		wg.Go(func() {
			page, _ := safeOptional(func() (Page[Series], error) { return svc.Search(rctx, s.Title, "", SearchAll) })
			titleHits = page.Items
		})
	}
	if opts.IncludeComicRecs && comicQuery != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if page, err := safeOptional(func() (Page[Series], error) {
				return svc.Search(rctx, comicQuery, "", SearchComic)
			}); err == nil {
				comicSearchHits = page.Items
			}
		}()
	}
	wg.Wait()

	seenAdapt := map[string]bool{}
	var adaptations []Adaptation

	// 1. Same-IP multi-season entries (including current series in season order).
	for _, sn := range seasons {
		if sn.SeriesID == "" || seenAdapt[sn.SeriesID] {
			continue
		}
		seenAdapt[sn.SeriesID] = true
		snSeries := Series{
			ID:            sn.SeriesID,
			Title:         firstNonEmptyString(sn.Title, sn.Label),
			CoverURL:      sn.CoverURL,
			EpisodeCount:  sn.EpisodeCount,
			ReleaseStatus: sn.ReleaseStatus,
			StatusText:    sn.StatusText,
		}
		isCurrent := sn.SeriesID == s.ID
		if isCurrent {
			snSeries = MergeRelatedSeries(snSeries, s)
		}
		adaptations = append(adaptations, Adaptation{
			Series:      snSeries,
			Kind:        AdaptationSeason,
			SeasonLabel: sn.Label,
			Current:     isCurrent,
		})
	}
	if !seenAdapt[s.ID] {
		seenAdapt[s.ID] = true
		curKind := AdaptationSameTitle
		if novel != nil {
			curKind = AdaptationSameNovel
		}
		adaptations = append([]Adaptation{{
			Series:  cloneSeries(s),
			Kind:    curKind,
			Current: true,
		}}, adaptations...)
	}

	// 2. 红果's own same-IP works, then same-novel / same-title siblings from
	// SearchAll.
	var candidates []Series
	for _, id := range sameIP {
		if !seenAdapt[id] {
			seenAdapt[id] = true
			candidates = append(candidates, Series{ID: id})
		}
	}
	official := len(candidates)
	for _, item := range searchHits {
		if item.ID == "" || seenAdapt[item.ID] || len(candidates) >= official+MaxVersionCandidates {
			continue
		}
		sameByBookID := novelBookID != "" && item.RelatedNovel != nil && strings.TrimSpace(item.RelatedNovel.BookID) == novelBookID
		if !sameByBookID && !SameWorkMatch(item.Title, matchKeys) {
			continue
		}
		seenAdapt[item.ID] = true
		candidates = append(candidates, item)
	}

	// Hydrate adaptation candidates (and non-current, non-upcoming seasons missing metadata)
	// via GetSeriesBatch so ContentType, Actors, Score, EpisodeCount, and RelatedNovel populate.
	var hydrateIDs []string
	for _, ad := range adaptations {
		if ad.Current || ad.Series.ID == "" || ad.Series.IsUpcoming() {
			continue
		}
		if ad.Series.Score == "" || ad.Series.ContentType == 0 || len(ad.Series.Actors) == 0 || ad.Series.RelatedNovel == nil {
			hydrateIDs = append(hydrateIDs, ad.Series.ID)
		}
	}
	for _, cand := range candidates {
		if cand.ID != "" && !slices.Contains(hydrateIDs, cand.ID) {
			hydrateIDs = append(hydrateIDs, cand.ID)
		}
	}
	byID := map[string]Series{}
	if len(hydrateIDs) > 0 && rctx.Err() == nil {
		for chunk := range slices.Chunk(hydrateIDs, RelatedHydrateBatchSize) {
			if rctx.Err() != nil {
				break
			}
			if details, err := safeOptional(func() ([]Series, error) {
				return svc.GetSeriesBatch(rctx, chunk)
			}); err == nil {
				for _, det := range details {
					if det.ID != "" {
						byID[det.ID] = det
					}
				}
			}
		}
	}

	for i := range adaptations {
		if adaptations[i].Current {
			continue
		}
		if det, ok := byID[adaptations[i].Series.ID]; ok {
			adaptations[i].Series = mergeSeriesMetaMissing(adaptations[i].Series, det)
		}
	}
	for i := range candidates {
		if det, ok := byID[candidates[i].ID]; ok {
			candidates[i] = MergeRelatedSeries(candidates[i], det)
		}
	}

	// Recover source novel from a matched hydrated adaptation if s itself omitted it.
	if novel == nil {
		for _, cand := range candidates {
			if novelHasIdentity(cand.RelatedNovel) {
				novel = cloneRelatedNovel(cand.RelatedNovel)
				break
			}
		}
	}
	if novel == nil {
		for _, ad := range adaptations {
			if !ad.Current && novelHasIdentity(ad.Series.RelatedNovel) {
				novel = cloneRelatedNovel(ad.Series.RelatedNovel)
				break
			}
		}
	}
	if novel != nil {
		if novelBookID == "" {
			novelBookID = strings.TrimSpace(novel.BookID)
		}
		if novelTitleKey == "" {
			for _, nt := range []string{novel.ShortTitle, novel.Title} {
				if k := NormTitleKey(nt); k != "" {
					novelTitleKey = k
					break
				}
			}
		}
		for i := range adaptations {
			if adaptations[i].Current && adaptations[i].Kind == AdaptationSameTitle {
				adaptations[i].Kind = AdaptationSameNovel
			}
		}
	}

	for i, cand := range candidates {
		if cand.Title == "" {
			continue // taken down: 红果 still lists it, without a detail
		}
		sameNovel := i < official || novelBookID != "" && cand.RelatedNovel != nil && strings.TrimSpace(cand.RelatedNovel.BookID) == novelBookID
		if !sameNovel && novelTitleKey != "" && SameWorkMatch(cand.Title, []string{novelTitleKey}) {
			sameNovel = true
		}
		kind := AdaptationSameTitle
		if sameNovel {
			kind = AdaptationSameNovel
		}
		adaptations = append(adaptations, Adaptation{
			Series: cand,
			Kind:   kind,
		})
	}

	// 3. Optional parallel same-genre motion-comic recommendations.
	var comicRecs []Series
	comicSeen := map[string]bool{}
	if opts.IncludeComicRecs {
		comicRecs, comicSeen = resolveComicRecs(rctx, svc, comicQuery, comicSearchHits, recommends, opts.CachedComics, seenAdapt, opts.AllowComicDiscover)
	}

	// 4. General related recommendations, excluding current, adaptations, and comicRecs.
	seenRec := map[string]bool{}
	var outRecs []Series
	for _, rec := range recommends {
		if rec.ID == "" || seenAdapt[rec.ID] || comicSeen[rec.ID] || seenRec[rec.ID] {
			continue
		}
		seenRec[rec.ID] = true
		outRecs = append(outRecs, rec)
	}

	producer := s.Producer
	for _, hit := range slices.Concat(searchHits, titleHits) {
		if hit.ID == s.ID {
			producer = firstNonEmptyString(producer, hit.Producer)
		}
	}
	return RelatedWorks{
		Producer:    producer,
		ProducerID:  s.ProducerID,
		Novel:       novel,
		Seasons:     seasons,
		Adaptations: adaptations,
		ComicRecs:   comicRecs,
		Recommends:  outRecs,
	}
}

func resolveComicRecs(
	ctx context.Context,
	svc Service,
	comicQuery string,
	comicSearchHits []Series,
	recommends []Series,
	cachedComics []Series,
	exclude map[string]bool,
	allowDiscover bool,
) ([]Series, map[string]bool) {
	cachedIDs := make(map[string]bool, len(cachedComics))
	for _, c := range cachedComics {
		if c.ID != "" {
			cachedIDs[c.ID] = true
		}
	}
	seen := map[string]bool{}
	var comics []Series
	var needHydrate []string

	add := func(item Series, trackHydrate bool) {
		if len(comics) >= MaxComicRecCount || item.ID == "" {
			return
		}
		if exclude[item.ID] || seen[item.ID] {
			return
		}
		seen[item.ID] = true
		if item.ContentType == 0 {
			item.ContentType = ContentTypeMotionComic
		}
		comics = append(comics, item)
		if trackHydrate && strings.TrimSpace(item.Score) == "" {
			needHydrate = append(needHydrate, item.ID)
		}
	}

	// Priority 1: Same-genre comic search hits.
	for _, item := range comicSearchHits {
		add(item, true)
	}
	// Priority 2: Comic entries already present in SeriesRecommend.
	// Live note (2026-12-29): official video_recommend_book also answers for
	// 漫剧 seriesID (code=0, 10 cards), and its book_id items hydrate through
	// multi_video_detail into real series cards, but many are related
	// content_type=1 dramas rather than 1004 motion comics. So comic filtering
	// here and the discover/search fallbacks below remain necessary.
	for _, rec := range recommends {
		if IsMotionComic(rec) || cachedIDs[rec.ID] {
			add(rec, true)
		}
	}
	// Priority 3: Cached 漫剧 discover entries matching the series genre first.
	if comicQuery != "" {
		for _, c := range cachedComics {
			if seriesMatchesGenre(c, comicQuery) {
				add(c, false)
			}
		}
	}
	if allowDiscover {
		for _, c := range cachedComics {
			add(c, false)
		}
		// Priority 4: Live Discover("漫剧") fallback for comic series when still short.
		if len(comics) < MinComicRecCount && ctx.Err() == nil {
			if page, err := safeOptional(func() (Page[Series], error) {
				return svc.Discover(ctx, comicDiscoverChannel, "")
			}); err == nil {
				for _, item := range page.Items {
					add(item, true)
				}
			}
		}
	}

	// Best-effort heat & episode hydration for newly fetched comic candidates.
	if len(needHydrate) > 0 && ctx.Err() == nil {
		batchIDs := needHydrate[:min(len(needHydrate), RelatedHydrateBatchSize)]
		if details, err := safeOptional(func() ([]Series, error) {
			return svc.GetSeriesBatch(ctx, batchIDs)
		}); err == nil && len(details) > 0 {
			byID := make(map[string]Series, len(details))
			for _, det := range details {
				if det.ID != "" {
					byID[det.ID] = det
				}
			}
			for i := range comics {
				if det, ok := byID[comics[i].ID]; ok {
					comics[i] = mergeSeriesMetaMissing(comics[i], det)
				}
			}
		}
	}

	return comics, seen
}

func comicGenreKeyword(s Series, novel *RelatedNovel) string {
	if cat := strings.TrimSpace(s.Category); cat != "" && !HasComicKeyword(cat) {
		return cat
	}
	for _, tag := range s.Tags {
		if t := strings.TrimSpace(tag); t != "" && !HasComicKeyword(t) {
			return t
		}
	}
	if novel != nil {
		for _, tag := range novel.Tags {
			if t := strings.TrimSpace(tag); t != "" && !HasComicKeyword(t) {
				return t
			}
		}
	}
	return ""
}

func seriesMatchesGenre(s Series, genre string) bool {
	g := strings.ToLower(strings.TrimSpace(genre))
	if g == "" {
		return false
	}
	if strings.Contains(strings.ToLower(s.Category), g) {
		return true
	}
	for _, tag := range s.Tags {
		if strings.Contains(strings.ToLower(tag), g) {
			return true
		}
	}
	return false
}

func novelHasIdentity(n *RelatedNovel) bool {
	if n == nil {
		return false
	}
	return strings.TrimSpace(n.BookID) != "" || strings.TrimSpace(n.Title) != "" || strings.TrimSpace(n.ShortTitle) != ""
}

func cloneRelatedNovel(n *RelatedNovel) *RelatedNovel {
	if n == nil {
		return nil
	}
	cp := *n
	if len(n.Tags) > 0 {
		cp.Tags = slices.Clone(n.Tags)
	}
	return &cp
}

func cloneSeries(s Series) Series {
	cp := s
	if len(s.Actors) > 0 {
		cp.Actors = slices.Clone(s.Actors)
	}
	if len(s.Tags) > 0 {
		cp.Tags = slices.Clone(s.Tags)
	}
	cp.RelatedNovel = cloneRelatedNovel(s.RelatedNovel)
	return cp
}

func cloneSeriesSlice(in []Series) []Series {
	if len(in) == 0 {
		return nil
	}
	out := make([]Series, len(in))
	for i, s := range in {
		out[i] = cloneSeries(s)
	}
	return out
}

func firstNonEmptyString(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
