package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"douyin/internal/comic"
	"douyin/internal/plugin"
)

func (c *Core) comicPluginMode(r *http.Request) (*pluginMode, error) {
	m, a, err := c.pathMode(r)
	if err != nil {
		return nil, err
	}
	pm, ok := a.(*pluginMode)
	if !ok {
		return nil, ErrUnsupported(c.modeMetaOf(m).Label + "不支持漫画功能")
	}
	return pm, nil
}

func (c *Core) comicReaderMode(r *http.Request) (*pluginMode, plugin.ComicReader, error) {
	pm, err := c.comicPluginMode(r)
	if err != nil {
		return nil, nil, err
	}
	cr, ok := pm.inst.(plugin.ComicReader)
	if !ok {
		return nil, nil, ErrUnsupported(pm.label() + "不支持漫画章节阅读")
	}
	return pm, cr, nil
}

func (c *Core) comicManagerMode(r *http.Request) (*pluginMode, *comic.Manager, error) {
	pm, err := c.comicPluginMode(r)
	if err != nil {
		return nil, nil, err
	}
	mp, ok := pm.inst.(comic.ManagerProvider)
	if !ok || mp.ComicManager() == nil {
		return nil, nil, ErrUnsupported(pm.label() + "不支持漫画源管理")
	}
	return pm, mp.ComicManager(), nil
}

// comicManager is m's comic library when m is a comic plugin with one.
func (c *Core) comicManager(m Mode) *comic.Manager {
	if manifest, ok := c.pluginManifest(m); !ok || !slices.Contains(manifest.EffectiveCapabilities(), "comic_sources") {
		return nil
	}
	a, err := c.mode(m)
	if err != nil {
		return nil
	}
	if pm, ok := a.(*pluginMode); ok {
		if mp, ok := pm.inst.(comic.ManagerProvider); ok {
			return mp.ComicManager()
		}
	}
	return nil
}

func comicError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, plugin.ErrUnsupported) {
		return ErrUnsupported("该插件不支持此漫画操作")
	}
	if errors.Is(err, comic.ErrSSRFBlocked) {
		return errBadRequest("漫画源地址指向本机或内网，已拒绝：" + err.Error())
	}
	if errors.Is(err, comic.ErrInvalidNetworkConfig) {
		return errBadRequest("漫画源网络配置无效：" + err.Error())
	}
	if errors.Is(err, comic.ErrPromptNotFound) {
		return errNotFound("弹窗不存在或已关闭")
	}
	return err
}

func unwrapComicChapterID(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) >= 3 && len(s)%2 == 1 {
		mid := len(s) / 2
		if s[mid] == '|' && s[:mid] == s[mid+1:] {
			return s[:mid]
		}
	}
	return s
}

func (p *pluginMode) comicSummariesToCards(fallbackSource string, summaries []comic.ComicSummary) []MediaCard {
	out := make([]MediaCard, 0, len(summaries))
	for _, s := range summaries {
		if strings.TrimSpace(s.ID) == "" {
			continue
		}
		sk := adaptFirst(s.SourceKey, fallbackSource)
		var posterURI string
		if strings.TrimSpace(s.Cover) != "" {
			posterURI = comic.EncodeComicImageURI(comic.ImageTicket{
				SourceKey: sk,
				ComicID:   s.ID,
				ImageKey:  s.Cover,
				Thumb:     true,
			})
		}
		var actors []string
		if sub := strings.TrimSpace(s.Subtitle); sub != "" {
			actors = []string{sub}
		}
		out = append(out, p.catalogCard(plugin.CatalogCard{
			ID:          comic.EncodeComicID(sk, s.ID),
			Title:       adaptFirst(s.Title, s.ID),
			ContentKind: "comic",
			PosterURL:   posterURI,
			Remarks:     s.Subtitle,
			Description: s.Description,
			Actors:      actors,
			Genres:      s.Tags,
		}))
	}
	return out
}

func comicCategoryFilterVisible(f comic.CategoryFilter, activeCat string) bool {
	if len(f.Options) == 0 {
		return false
	}
	if activeCat == "" {
		return true
	}
	if len(f.ShowWhen) > 0 && !slices.Contains(f.ShowWhen, activeCat) {
		return false
	}
	if len(f.NotShowWhen) > 0 && slices.Contains(f.NotShowWhen, activeCat) {
		return false
	}
	return true
}

func comicFilterHasOption(opts []comic.SettingOption, val string) bool {
	for _, o := range opts {
		if o.Value == val {
			return true
		}
	}
	return false
}

func comicDefaultFilterValue(f comic.CategoryFilter) string {
	if f.Default != "" && comicFilterHasOption(f.Options, f.Default) {
		return f.Default
	}
	if len(f.Options) > 0 {
		return f.Options[0].Value
	}
	return ""
}

// comicExploreFeed serves GET /api/v1/modes/{mode}/feed?channel=explore for comic plugins,
// returning dynamic source/tab filters alongside either shelves or items.
func (p *pluginMode) comicExploreFeed(ctx context.Context, mgr *comic.Manager, _ plugin.ChannelSpec, q FeedQuery) (FeedPage, error) {
	enabled := mgr.EnabledSources()
	if len(enabled) == 0 {
		return FeedPage{Shelves: []Shelf{}, Items: []MediaCard{}}, nil
	}

	exploreSources := make([]comic.SourceMeta, 0, len(enabled))
	for _, s := range enabled {
		if s.HasExplore {
			exploreSources = append(exploreSources, s)
		}
	}
	if len(exploreSources) == 0 {
		exploreSources = enabled
	}

	requested := strings.TrimSpace(q.Filter.Get("source"))
	page := max(1, adaptAtoi(q.Cursor))
	rawTabIdx, _ := strconv.Atoi(strings.TrimSpace(q.Filter.Get("tab")))

	var candidates []comic.SourceMeta
	explicitFound := false
	if requested != "" {
		for _, s := range exploreSources {
			if s.Key == requested {
				candidates = []comic.SourceMeta{s}
				explicitFound = true
				break
			}
		}
		if !explicitFound {
			for _, s := range enabled {
				if s.Key == requested {
					candidates = []comic.SourceMeta{s}
					explicitFound = true
					break
				}
			}
		}
	}
	if !explicitFound {
		if page == 1 && len(exploreSources) > 1 {
			candidates = exploreSources[:min(3, len(exploreSources))]
		} else {
			candidates = exploreSources[:1]
		}
	}

	var (
		chosen    comic.SourceMeta
		activeTab int
		exp       comic.ExplorePage
		err       error
	)
	for _, cand := range candidates {
		tabIdx := rawTabIdx
		if tabIdx < 0 || (len(cand.ExploreTabs) > 0 && tabIdx >= len(cand.ExploreTabs)) {
			tabIdx = 0
		}
		chosen = cand
		activeTab = tabIdx
		exp, err = mgr.Explore(ctx, cand.Key, tabIdx, page, q.Cursor)
		if err == nil {
			break
		}
	}
	if err != nil {
		return FeedPage{}, comicError(err)
	}

	var filters []FilterGroup
	if len(exploreSources) > 1 {
		srcOpts := make([]FilterOption, 0, len(exploreSources))
		for _, s := range exploreSources {
			srcOpts = append(srcOpts, FilterOption{
				Value: s.Key,
				Label: adaptFirst(s.Name, s.Key),
			})
		}
		filters = append(filters, FilterGroup{
			Key:     "source",
			Label:   "漫画源",
			Options: srcOpts,
		})
	}
	if len(chosen.ExploreTabs) > 1 {
		tabOpts := make([]FilterOption, 0, len(chosen.ExploreTabs))
		for i, t := range chosen.ExploreTabs {
			idx := t.Index
			if idx < 0 {
				idx = i
			}
			tabOpts = append(tabOpts, FilterOption{
				Value: strconv.Itoa(idx),
				Label: adaptFirst(t.Title, fmt.Sprintf("分页 %d", idx+1)),
			})
		}
		filters = append(filters, FilterGroup{
			Key:     "tab",
			Label:   "栏目",
			Options: tabOpts,
		})
	}

	out := FeedPage{Filters: filters}
	for i, sh := range exp.Shelves {
		cards := p.comicSummariesToCards(chosen.Key, sh.Items)
		if len(cards) == 0 {
			continue
		}
		out.Shelves = append(out.Shelves, Shelf{
			ID:     fmt.Sprintf("explore-%s-%d", chosen.Key, i),
			Title:  adaptFirst(sh.Title, chosen.Name),
			Aspect: Aspect2x3,
			Items:  cards,
		})
	}
	if len(exp.Items) > 0 {
		cards := p.comicSummariesToCards(chosen.Key, exp.Items)
		out.Items = cards
		if len(out.Shelves) == 0 {
			tabTitle := chosen.Name
			if activeTab >= 0 && activeTab < len(chosen.ExploreTabs) && strings.TrimSpace(chosen.ExploreTabs[activeTab].Title) != "" {
				tabTitle = chosen.ExploreTabs[activeTab].Title
			}
			out.Shelves = append(out.Shelves, Shelf{
				ID:     "explore-" + chosen.Key,
				Title:  adaptFirst(tabTitle, chosen.Name, chosen.Key),
				Aspect: Aspect2x3,
				Items:  cards,
			})
		}
	}
	if exp.HasMore {
		out.HasMore = true
		out.NextCursor = adaptFirst(exp.NextCursor, strconv.Itoa(page+1))
	} else if exp.MaxPage > 0 && page < exp.MaxPage {
		out.HasMore = true
		out.NextCursor = strconv.Itoa(page + 1)
	}
	return out, nil
}

// comicCategoryFeed serves GET /api/v1/modes/{mode}/feed?channel=category for comic plugins,
// returning dynamic source, flattened category, and category-dependent filter dimensions (opt0, opt1, ...).
func (p *pluginMode) comicCategoryFeed(ctx context.Context, mgr *comic.Manager, _ plugin.ChannelSpec, q FeedQuery) (FeedPage, error) {
	enabled := mgr.EnabledSources()
	if len(enabled) == 0 {
		return FeedPage{Items: []MediaCard{}}, nil
	}

	catSources := make([]comic.SourceMeta, 0, len(enabled))
	for _, s := range enabled {
		if s.HasCategory {
			catSources = append(catSources, s)
		}
	}
	if len(catSources) == 0 {
		return FeedPage{Items: []MediaCard{}}, nil
	}

	requested := strings.TrimSpace(q.Filter.Get("source"))
	chosen := catSources[0]
	if requested != "" {
		for _, s := range catSources {
			if s.Key == requested {
				chosen = s
				break
			}
		}
	}

	catPage, err := mgr.Categories(ctx, chosen.Key)
	if err != nil {
		return FeedPage{}, comicError(err)
	}

	var filters []FilterGroup
	if len(catSources) > 1 {
		srcOpts := make([]FilterOption, 0, len(catSources))
		for _, s := range catSources {
			srcOpts = append(srcOpts, FilterOption{
				Value: s.Key,
				Label: adaptFirst(s.Name, s.Key),
			})
		}
		filters = append(filters, FilterGroup{
			Key:     "source",
			Label:   "漫画源",
			Options: srcOpts,
		})
	}

	type flatCat struct {
		Label    string
		Category string
		Param    string
	}
	var flatCats []flatCat
	seenCats := make(map[string]bool)
	for _, part := range catPage.Parts {
		for _, item := range part.Categories {
			catVal := adaptFirst(item.Category, item.Label)
			if catVal == "" || seenCats[catVal] {
				continue
			}
			seenCats[catVal] = true
			flatCats = append(flatCats, flatCat{
				Label:    adaptFirst(item.Label, item.Category),
				Category: catVal,
				Param:    item.Param,
			})
		}
	}
	if len(flatCats) == 0 {
		return FeedPage{Filters: filters, Items: []MediaCard{}}, nil
	}

	catOpts := make([]FilterOption, 0, len(flatCats))
	for _, fc := range flatCats {
		catOpts = append(catOpts, FilterOption{
			Value: fc.Category,
			Label: fc.Label,
		})
	}
	filters = append(filters, FilterGroup{
		Key:     "category",
		Label:   adaptFirst(catPage.Title, "分类"),
		Options: catOpts,
	})

	reqCat := strings.TrimSpace(q.Filter.Get("category"))
	matchedCat := flatCats[0]
	if reqCat != "" {
		for _, fc := range flatCats {
			if fc.Category == reqCat || fc.Label == reqCat {
				matchedCat = fc
				break
			}
		}
	}
	activeCat := matchedCat.Category
	activeParam := matchedCat.Param
	if activeParam == "" {
		activeParam = strings.TrimSpace(q.Filter.Get("param"))
	}

	var legacyOpts []string
	if rawOpts := strings.TrimSpace(q.Filter.Get("options")); rawOpts != "" {
		for _, part := range strings.Split(rawOpts, ",") {
			legacyOpts = append(legacyOpts, strings.TrimSpace(part))
		}
	}

	selectedOpts := make([]string, 0, len(catPage.Filters))
	visIdx := 0
	for _, f := range catPage.Filters {
		if !comicCategoryFilterVisible(f, activeCat) {
			continue
		}
		optKey := fmt.Sprintf("opt%d", visIdx)
		groupOpts := make([]FilterOption, 0, len(f.Options))
		for _, o := range f.Options {
			groupOpts = append(groupOpts, FilterOption{
				Value: o.Value,
				Label: adaptFirst(o.Text, o.Value, "全部"),
			})
		}
		filters = append(filters, FilterGroup{
			Key:     optKey,
			Label:   adaptFirst(f.Label, fmt.Sprintf("筛选 %d", visIdx+1)),
			Options: groupOpts,
		})

		var chosenVal string
		matchedOpt := false
		if q.Filter.Has(optKey) {
			v := strings.TrimSpace(q.Filter.Get(optKey))
			if comicFilterHasOption(f.Options, v) {
				chosenVal = v
				matchedOpt = true
			}
		}
		if !matchedOpt && visIdx < len(legacyOpts) && comicFilterHasOption(f.Options, legacyOpts[visIdx]) {
			chosenVal = legacyOpts[visIdx]
			matchedOpt = true
		}
		if !matchedOpt {
			chosenVal = comicDefaultFilterValue(f)
		}
		selectedOpts = append(selectedOpts, chosenVal)
		visIdx++
	}

	page := max(1, adaptAtoi(q.Cursor))
	sp, err := mgr.CategoryComics(ctx, chosen.Key, activeCat, activeParam, selectedOpts, page)
	if err != nil {
		return FeedPage{}, comicError(err)
	}

	out := FeedPage{
		Filters: filters,
		Items:   p.comicSummariesToCards(chosen.Key, sp.Items),
	}
	if sp.HasMore {
		out.HasMore = true
		out.NextCursor = adaptFirst(sp.NextCursor, strconv.Itoa(page+1))
	} else if sp.MaxPage > 0 && page < sp.MaxPage {
		out.HasMore = true
		out.NextCursor = strconv.Itoa(page + 1)
	}
	return out, nil
}

// comicChapter serves GET /api/v1/modes/{mode}/comic/chapter?id=<bookId>&ep=<chapterId>.
func (c *Core) comicChapter(r *http.Request) (any, error) {
	pm, cr, err := c.comicReaderMode(r)
	if err != nil {
		return nil, err
	}
	q := r.URL.Query()
	bookID := adaptFirst(q.Get("id"), q.Get("book"))
	if bookID == "" {
		return nil, errBadRequest("缺少 id")
	}
	chapterID := unwrapComicChapterID(adaptFirst(q.Get("ep"), q.Get("item")))
	ch, err := cr.ComicChapter(r.Context(), bookID, chapterID)
	if err != nil {
		return nil, comicError(err)
	}

	pages := make([]ComicPageWire, 0, len(ch.Pages))
	for i, pg := range ch.Pages {
		idx := pg.Index
		if idx == 0 && i > 0 {
			idx = i
		}
		pages = append(pages, ComicPageWire{
			Index:  idx,
			URL:    pm.mediaImageURL(pg.URL),
			Width:  pg.Width,
			Height: pg.Height,
		})
	}
	return ComicChapterWire{
		BookID:    ch.BookID,
		BookTitle: ch.BookTitle,
		ChapterID: ch.ChapterID,
		Title:     ch.Title,
		Index:     ch.Index,
		Total:     ch.Total,
		PrevID:    ch.PrevID,
		NextID:    ch.NextID,
		PageIndex: ch.PageIndex,
		Pages:     pages,
	}, nil
}

// comicProgress serves POST /api/v1/modes/{mode}/comic/progress.
func (c *Core) comicProgress(r *http.Request) (any, error) {
	_, cr, err := c.comicReaderMode(r)
	if err != nil {
		return nil, err
	}
	var body ComicProgressWire
	if err := decodeBody(r, &body); err != nil {
		return nil, err
	}
	body.BookID = strings.TrimSpace(body.BookID)
	body.ChapterID = unwrapComicChapterID(body.ChapterID)
	if body.BookID == "" || body.ChapterID == "" {
		return nil, errBadRequest("缺少 bookId 或 chapterId")
	}
	if err := cr.SaveComicProgress(r.Context(), plugin.ComicProgress{
		BookID:         body.BookID,
		ChapterID:      body.ChapterID,
		ChapterTitle:   body.ChapterTitle,
		ChapterIndex:   body.ChapterIndex,
		PageIndex:      body.PageIndex,
		TotalPages:     body.TotalPages,
		ScrollFraction: body.ScrollFraction,
	}); err != nil {
		return nil, comicError(err)
	}
	return map[string]bool{"ok": true}, nil
}

// comicImage serves GET /api/v1/modes/{mode}/comic/image?ticket=<encoded>.
func (c *Core) comicImage(w http.ResponseWriter, r *http.Request) {
	m, ok := c.parseMode(strings.TrimSpace(r.PathValue("mode")))
	if !ok {
		writeError(w, errNotFound("未知模式："+r.PathValue("mode")))
		return
	}
	ticket := strings.TrimSpace(r.URL.Query().Get("ticket"))
	if ticket == "" {
		writeError(w, errBadRequest("缺少 ticket"))
		return
	}
	a, err := c.mode(m)
	if err != nil {
		writeError(w, asError(err))
		return
	}
	pm, ok := a.(*pluginMode)
	if !ok {
		writeError(w, ErrUnsupported("该模式不支持漫画图片代理"))
		return
	}

	w.Header().Add("Vary", "Accept")
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()

	var (
		data []byte
		ct   string
	)
	if mp, ok := pm.inst.(comic.ManagerProvider); ok && mp.ComicManager() != nil {
		data, ct, err = mp.ComicManager().FetchImageByTicket(ctx, ticket)
	} else {
		var handled bool
		data, ct, handled, err = pm.Image(ctx, comic.ImageScheme+ticket)
		if err == nil && !handled {
			err = ErrUnsupported("该插件不支持漫画图片代理")
		}
	}
	if err != nil {
		writeError(w, asError(comicError(err)))
		return
	}
	data, ct = maybeTranscodeHEIC(r, ct, data)
	writeImage(w, ct, data)
}

// comicSources serves GET /api/v1/modes/{mode}/comic/sources.
func (c *Core) comicSources(r *http.Request) (any, error) {
	_, mgr, err := c.comicManagerMode(r)
	if err != nil {
		return nil, err
	}
	repos := mgr.Repos()
	if repos == nil {
		repos = []comic.RepoSubscription{}
	}
	sources := mgr.Sources()
	if sources == nil {
		sources = []comic.SourceMeta{}
	}
	return ComicSourcesWire{Repos: repos, Sources: sources}, nil
}

// comicAddRepo serves POST /api/v1/modes/{mode}/comic/repos.
func (c *Core) comicAddRepo(r *http.Request) (any, error) {
	_, mgr, err := c.comicManagerMode(r)
	if err != nil {
		return nil, err
	}
	var body struct {
		URL string `json:"url"`
	}
	if err := decodeBody(r, &body); err != nil {
		return nil, err
	}
	body.URL = strings.TrimSpace(body.URL)
	if body.URL == "" {
		return nil, errBadRequest("缺少 url")
	}
	sub, err := mgr.AddRepo(r.Context(), body.URL)
	if err != nil {
		return nil, comicError(err)
	}
	return sub, nil
}

// comicRefreshRepo serves POST /api/v1/modes/{mode}/comic/repos/refresh.
func (c *Core) comicRefreshRepo(r *http.Request) (any, error) {
	_, mgr, err := c.comicManagerMode(r)
	if err != nil {
		return nil, err
	}
	var body struct {
		URL string `json:"url"`
	}
	if err := decodeBody(r, &body); err != nil {
		return nil, err
	}
	body.URL = strings.TrimSpace(body.URL)
	if body.URL == "" {
		return nil, errBadRequest("缺少 url")
	}
	sub, err := mgr.RefreshRepo(r.Context(), body.URL)
	if err != nil {
		return nil, comicError(err)
	}
	return sub, nil
}

// comicRemoveRepo serves DELETE /api/v1/modes/{mode}/comic/repos.
func (c *Core) comicRemoveRepo(r *http.Request) (any, error) {
	_, mgr, err := c.comicManagerMode(r)
	if err != nil {
		return nil, err
	}
	rawURL := strings.TrimSpace(r.URL.Query().Get("url"))
	if rawURL == "" && r.Body != nil {
		var body struct {
			URL string `json:"url"`
		}
		if raw, _ := io.ReadAll(io.LimitReader(r.Body, maxBody)); len(bytesTrimSpace(raw)) > 0 {
			if err := decodeJSONBytes(raw, &body); err != nil {
				return nil, err
			}
			rawURL = strings.TrimSpace(body.URL)
		}
	}
	if rawURL == "" {
		return nil, errBadRequest("缺少 url")
	}
	if err := mgr.RemoveRepo(rawURL); err != nil {
		return nil, comicError(err)
	}
	return map[string]bool{"ok": true}, nil
}

// comicInstallSource serves POST /api/v1/modes/{mode}/comic/sources.
func (c *Core) comicInstallSource(r *http.Request) (any, error) {
	pm, mgr, err := c.comicManagerMode(r)
	if err != nil {
		return nil, err
	}
	var body struct {
		URL        string `json:"url"`
		Script     string `json:"script"`
		RepoURL    string `json:"repoUrl"`
		AllowLocal bool   `json:"allowLocal"`
	}
	if err := decodeBody(r, &body); err != nil {
		return nil, err
	}
	var meta comic.SourceMeta
	switch {
	case strings.TrimSpace(body.Script) != "":
		meta, err = mgr.InstallSourceScript(body.Script, strings.TrimSpace(body.URL), strings.TrimSpace(body.RepoURL), body.AllowLocal)
	case strings.TrimSpace(body.URL) != "":
		meta, err = mgr.InstallSourceFromURL(r.Context(), strings.TrimSpace(body.URL), strings.TrimSpace(body.RepoURL), body.AllowLocal)
	default:
		return nil, errBadRequest("缺少 url 或 script")
	}
	if err != nil {
		return nil, comicError(err)
	}
	pm.Trim()
	return meta, nil
}

// comicUpdateSource serves PUT /api/v1/modes/{mode}/comic/sources/{key}.
func (c *Core) comicUpdateSource(r *http.Request) (any, error) {
	pm, mgr, err := c.comicManagerMode(r)
	if err != nil {
		return nil, err
	}
	key := strings.TrimSpace(r.PathValue("key"))
	if key == "" {
		return nil, errBadRequest("缺少漫画源 key")
	}
	var body struct {
		Enabled     *bool          `json:"enabled"`
		AllowLocal  *bool          `json:"allowLocal"`
		NetworkMode *string        `json:"networkMode"`
		ProxyURL    *string        `json:"proxyUrl"`
		Settings    map[string]any `json:"settings"`
		CallbackKey string         `json:"callbackKey"`
	}
	if err := decodeBody(r, &body); err != nil {
		return nil, err
	}
	var current comic.SourceMeta
	found := false
	for _, s := range mgr.Sources() {
		if s.Key == key {
			current = s
			found = true
			break
		}
	}
	if !found {
		return nil, errNotFound("未知漫画源：" + key)
	}
	if body.Enabled != nil {
		if err := mgr.SetSourceEnabled(key, *body.Enabled); err != nil {
			return nil, comicError(err)
		}
	}
	if body.AllowLocal != nil {
		if err := mgr.SetSourceAllowLocal(key, *body.AllowLocal); err != nil {
			return nil, comicError(err)
		}
	}
	if body.NetworkMode != nil || body.ProxyURL != nil {
		nextMode := current.NetworkMode
		nextProxy := current.ProxyURL
		if body.NetworkMode != nil {
			nextMode = *body.NetworkMode
		}
		if body.ProxyURL != nil {
			nextProxy = *body.ProxyURL
		}
		if err := mgr.SetSourceNetwork(key, nextMode, nextProxy); err != nil {
			return nil, comicError(err)
		}
	}
	for k, v := range body.Settings {
		if err := mgr.SetSourceSetting(key, k, v); err != nil {
			return nil, comicError(err)
		}
	}
	if cbKey := strings.TrimSpace(body.CallbackKey); cbKey != "" {
		cbCtx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
		defer cancel()
		if err := mgr.RunSourceSettingCallback(cbCtx, key, cbKey); err != nil {
			return nil, comicError(err)
		}
	}
	pm.Trim()
	for _, s := range mgr.Sources() {
		if s.Key == key {
			return s, nil
		}
	}
	return nil, errNotFound("未知漫画源：" + key)
}

// comicRemoveSource serves DELETE /api/v1/modes/{mode}/comic/sources/{key}.
func (c *Core) comicRemoveSource(r *http.Request) (any, error) {
	pm, mgr, err := c.comicManagerMode(r)
	if err != nil {
		return nil, err
	}
	key := strings.TrimSpace(r.PathValue("key"))
	if key == "" {
		return nil, errBadRequest("缺少漫画源 key")
	}
	if err := mgr.RemoveSource(key); err != nil {
		return nil, comicError(err)
	}
	pm.Trim()
	return map[string]bool{"ok": true}, nil
}

// comicSourceAuth serves POST /api/v1/modes/{mode}/comic/sources/{key}/auth.
func (c *Core) comicSourceAuth(r *http.Request) (any, error) {
	pm, mgr, err := c.comicManagerMode(r)
	if err != nil {
		return nil, err
	}
	key := strings.TrimSpace(r.PathValue("key"))
	if key == "" {
		return nil, errBadRequest("缺少漫画源 key")
	}
	var body struct {
		Action    string `json:"action"`
		Username  string `json:"username"`
		Password  string `json:"password"`
		Cookie    string `json:"cookie"`
		URL       string `json:"url"`
		UserAgent string `json:"userAgent"`
	}
	if err := decodeBody(r, &body); err != nil {
		return nil, err
	}

	// Drain any stale notices for this source so message reflects notices
	// emitted during this auth call.
	_ = mgr.DrainNotices(key)

	switch strings.ToLower(strings.TrimSpace(body.Action)) {
	case "login":
		loginCtx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
		defer cancel()
		err = mgr.SourceLogin(loginCtx, key, body.Username, body.Password)
	case "cookie", "webview":
		err = mgr.SourceImportWebCookies(r.Context(), key, body.URL, body.Cookie, body.UserAgent)
	case "logout":
		err = mgr.SourceLogout(r.Context(), key)
	default:
		return nil, errBadRequest("未知认证操作：" + body.Action)
	}
	if err != nil {
		return nil, comicError(err)
	}
	pm.Trim()

	signedIn := false
	for _, s := range mgr.Sources() {
		if s.Key == key {
			signedIn = s.SignedIn
			break
		}
	}
	var message string
	if notices := mgr.DrainNotices(key); len(notices) > 0 {
		last := notices[len(notices)-1]
		if last.Title != "" && last.Message != "" {
			message = last.Title + ": " + last.Message
		} else {
			message = adaptFirst(last.Message, last.Title)
		}
	}
	return map[string]any{"ok": true, "signedIn": signedIn, "message": message}, nil
}

// comicPrompts serves GET /api/v1/modes/{mode}/comic/prompts.
func (c *Core) comicPrompts(r *http.Request) (any, error) {
	_, mgr, err := c.comicManagerMode(r)
	if err != nil {
		return nil, err
	}
	prompts := mgr.PendingPrompts()
	if prompts == nil {
		prompts = []comic.PromptRequest{}
	}
	var notices []comic.PromptNotice
	if strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("drain")), "1") ||
		strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("drain")), "true") {
		notices = mgr.DrainNotices(strings.TrimSpace(r.URL.Query().Get("source")))
	} else {
		notices = mgr.PeekNotices()
	}
	if notices == nil {
		notices = []comic.PromptNotice{}
	}
	return ComicPromptsWire{Prompts: prompts, Notices: notices}, nil
}

// comicRespondPrompt serves POST /api/v1/modes/{mode}/comic/prompts/{id}.
func (c *Core) comicRespondPrompt(r *http.Request) (any, error) {
	_, mgr, err := c.comicManagerMode(r)
	if err != nil {
		return nil, err
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		return nil, errBadRequest("缺少弹窗 id")
	}
	var reply comic.PromptReply
	if err := decodeBody(r, &reply); err != nil {
		return nil, err
	}
	if err := mgr.RespondPrompt(id, reply); err != nil {
		return nil, comicError(err)
	}
	return map[string]bool{"ok": true}, nil
}

// comicCategories serves GET /api/v1/modes/{mode}/comic/categories?source=...
func (c *Core) comicCategories(r *http.Request) (any, error) {
	_, mgr, err := c.comicManagerMode(r)
	if err != nil {
		return nil, err
	}
	sourceKey := strings.TrimSpace(r.URL.Query().Get("source"))
	if sourceKey == "" {
		enabled := mgr.EnabledSources()
		for _, s := range enabled {
			if s.HasCategory {
				sourceKey = s.Key
				break
			}
		}
		if sourceKey == "" && len(enabled) > 0 {
			sourceKey = enabled[0].Key
		}
	}
	if sourceKey == "" {
		return comic.CategoryPage{Parts: []comic.CategoryPart{}, Filters: []comic.CategoryFilter{}}, nil
	}
	cp, err := mgr.Categories(r.Context(), sourceKey)
	if err != nil {
		return nil, comicError(err)
	}
	return cp, nil
}

func (p *pluginMode) comicShelfWire(entries []comic.ShelfEntry) ComicShelfWire {
	items := make([]comic.ShelfEntry, 0, len(entries))
	for _, e := range entries {
		cp := e
		if strings.TrimSpace(cp.Cover) != "" {
			if ticket, ok := comic.DecodeComicImageURI(cp.Cover); ok {
				cp.Cover = p.comicImageURL(comic.EncodeImageTicket(ticket))
			} else if !strings.Contains(cp.Cover, "/comic/image?ticket=") {
				cp.Cover = p.comicImageURL(comic.EncodeImageTicket(comic.ImageTicket{
					SourceKey: cp.SourceKey,
					ComicID:   cp.ComicID,
					ImageKey:  cp.Cover,
					Thumb:     true,
				}))
			}
		}
		items = append(items, cp)
	}
	return ComicShelfWire{Items: items}
}

func unwrapShelfCoverKey(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if t, ok := comic.DecodeComicImageURI(raw); ok {
		return t.ImageKey
	}
	if u, err := url.Parse(raw); err == nil && strings.HasSuffix(u.Path, "/comic/image") {
		if tk := u.Query().Get("ticket"); tk != "" {
			if t, err := comic.DecodeImageTicket(tk); err == nil {
				return t.ImageKey
			}
		}
	}
	return raw
}

// comicShelf serves GET /api/v1/modes/{mode}/comic/shelf.
func (c *Core) comicShelf(r *http.Request) (any, error) {
	pm, mgr, err := c.comicManagerMode(r)
	if err != nil {
		return nil, err
	}
	return pm.comicShelfWire(mgr.Shelf()), nil
}

// comicAddToShelf serves POST /api/v1/modes/{mode}/comic/shelf.
func (c *Core) comicAddToShelf(r *http.Request) (any, error) {
	_, mgr, err := c.comicManagerMode(r)
	if err != nil {
		return nil, err
	}
	var body struct {
		ID string `json:"id"`
		comic.ShelfEntry
	}
	if err := decodeBody(r, &body); err != nil {
		return nil, err
	}
	entry := body.ShelfEntry
	if (entry.SourceKey == "" || entry.ComicID == "") && strings.TrimSpace(body.ID) != "" {
		if sk, cid, ok := comic.DecodeComicID(strings.TrimSpace(body.ID)); ok {
			entry.SourceKey = adaptFirst(entry.SourceKey, sk)
			entry.ComicID = adaptFirst(entry.ComicID, cid)
		}
	}
	entry.SourceKey = strings.TrimSpace(entry.SourceKey)
	entry.ComicID = strings.TrimSpace(entry.ComicID)
	if entry.SourceKey == "" || entry.ComicID == "" {
		return nil, errBadRequest("缺少 sourceKey 或 comicId")
	}
	entry.Cover = unwrapShelfCoverKey(entry.Cover)
	if entry.Title == "" {
		if det, derr := mgr.Detail(r.Context(), entry.SourceKey, entry.ComicID); derr == nil {
			entry.Title = adaptFirst(det.Title, entry.ComicID)
			if entry.Cover == "" {
				entry.Cover = det.Cover
			}
			if entry.LatestUpdateTime == "" {
				entry.LatestUpdateTime = det.UpdateTime
			}
			if entry.TotalChapters == 0 {
				total := 0
				for _, g := range det.Chapters {
					total += len(g.Chapters)
				}
				entry.TotalChapters = total
			}
		} else {
			entry.Title = entry.ComicID
		}
	}
	if err := mgr.AddToShelf(entry); err != nil {
		return nil, comicError(err)
	}
	return map[string]bool{"ok": true}, nil
}

// comicRemoveFromShelf serves DELETE /api/v1/modes/{mode}/comic/shelf.
func (c *Core) comicRemoveFromShelf(r *http.Request) (any, error) {
	_, mgr, err := c.comicManagerMode(r)
	if err != nil {
		return nil, err
	}
	q := r.URL.Query()
	sourceKey := strings.TrimSpace(q.Get("sourceKey"))
	comicID := strings.TrimSpace(q.Get("comicId"))
	if (sourceKey == "" || comicID == "") && q.Get("id") != "" {
		if sk, cid, ok := comic.DecodeComicID(strings.TrimSpace(q.Get("id"))); ok {
			sourceKey, comicID = sk, cid
		}
	}
	if (sourceKey == "" || comicID == "") && r.Body != nil {
		var body struct {
			ID        string `json:"id"`
			SourceKey string `json:"sourceKey"`
			ComicID   string `json:"comicId"`
		}
		if raw, _ := io.ReadAll(io.LimitReader(r.Body, maxBody)); len(bytesTrimSpace(raw)) > 0 {
			if err := decodeJSONBytes(raw, &body); err != nil {
				return nil, err
			}
			sourceKey = adaptFirst(sourceKey, strings.TrimSpace(body.SourceKey))
			comicID = adaptFirst(comicID, strings.TrimSpace(body.ComicID))
			if (sourceKey == "" || comicID == "") && strings.TrimSpace(body.ID) != "" {
				if sk, cid, ok := comic.DecodeComicID(strings.TrimSpace(body.ID)); ok {
					sourceKey, comicID = sk, cid
				}
			}
		}
	}
	if sourceKey == "" || comicID == "" {
		return nil, errBadRequest("缺少 id 或 sourceKey/comicId")
	}
	if err := mgr.RemoveFromShelf(sourceKey, comicID); err != nil {
		return nil, comicError(err)
	}
	return map[string]bool{"ok": true}, nil
}

// comicCheckShelfUpdates serves POST /api/v1/modes/{mode}/comic/shelf/check-updates.
func (c *Core) comicCheckShelfUpdates(r *http.Request) (any, error) {
	pm, mgr, err := c.comicManagerMode(r)
	if err != nil {
		return nil, err
	}
	entries, err := mgr.CheckShelfUpdates(r.Context())
	if err != nil {
		return nil, comicError(err)
	}
	return pm.comicShelfWire(entries), nil
}

func decodeJSONBytes(raw []byte, v any) error {
	if err := decodeBody(&http.Request{Body: io.NopCloser(strings.NewReader(string(raw)))}, v); err != nil {
		return err
	}
	return nil
}
