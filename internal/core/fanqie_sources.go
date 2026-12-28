package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"douyin/internal/fq"
)

// 自定义书源 on the phones (#1652): the desktop's declarative JSON sources, in
// its file. Their books are searched with 番茄's and read the same way, by
// their fq.BookRef.

// fqSourceSearchTimeout bounds what a slow source adds to a search.
const fqSourceSearchTimeout = 8 * time.Second

// FanqieSource is a custom book source in GET /api/v1/fanqie/sources.
type FanqieSource struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	BaseURL string `json:"baseUrl"`
	Enabled bool   `json:"enabled"`
	// Readable is whether it has the rules to open a book, not only find it.
	Readable bool `json:"readable"`
}

// FanqieSources answers each /api/v1/fanqie/sources call with the list as it
// is then; Added counts what a POST imported.
type FanqieSources struct {
	Sources []FanqieSource `json:"sources"`
	Added   int            `json:"added,omitempty"`
}

func (f *fanqieMode) sources(added int) FanqieSources {
	out := FanqieSources{Sources: []FanqieSource{}, Added: added}
	for _, s := range f.svc.ListSources() {
		out.Sources = append(out.Sources, FanqieSource{
			ID: s.ID, Name: firstNonEmptyString(s.Name, s.ID), BaseURL: s.BaseURL, Enabled: s.Enabled,
			Readable: s.Directory != nil && s.Chapter != nil,
		})
	}
	return out
}

func (c *Core) fqSources(*http.Request) (any, error) {
	f, err := c.fanqie()
	if err != nil {
		return nil, err
	}
	return f.sources(0), nil
}

// fqImportSources is POST /api/v1/fanqie/sources: text is a source's JSON, a
// list of them, or a link to either.
func (c *Core) fqImportSources(r *http.Request) (any, error) {
	f, err := c.fanqie()
	if err != nil {
		return nil, err
	}
	var in struct {
		Text string `json:"text"`
	}
	if err := decodeBody(r, &in); err != nil {
		return nil, err
	}
	text, added := strings.TrimSpace(in.Text), 0
	if fq.LooksLikeSourceURL(text) {
		added, err = f.svc.ImportSourcesFromURL(r.Context(), text)
	} else {
		added, err = f.svc.ImportSourcesJSON([]byte(text))
	}
	if err != nil {
		return nil, errBadRequest(fqSourceError(err))
	}
	if added == 0 {
		return nil, errBadRequest("内容里没有可导入的书源")
	}
	return f.sources(added), nil
}

func (c *Core) fqUpdateSource(r *http.Request) (any, error) {
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if err := decodeBody(r, &in); err != nil {
		return nil, err
	}
	return c.fqChangeSource(r, func(svc *fq.Service, id string) error { return svc.SetSourceEnabled(id, in.Enabled) })
}

func (c *Core) fqDeleteSource(r *http.Request) (any, error) {
	return c.fqChangeSource(r, (*fq.Service).DeleteSource)
}

func (c *Core) fqChangeSource(r *http.Request, change func(*fq.Service, string) error) (any, error) {
	f, err := c.fanqie()
	if err != nil {
		return nil, err
	}
	if err := change(f.svc, r.PathValue("id")); errors.Is(err, fq.ErrNotFound) {
		return nil, errNotFound("没有这个书源")
	} else if err != nil {
		return nil, err
	}
	return f.sources(0), nil
}

// fqSourceError says in a line why a source was not imported; the desktop's
// fqFormatSourceImportErr has more room.
func fqSourceError(err error) string {
	var se *fq.SourceImportError
	if errors.As(err, &se) {
		at := se.Field
		if se.Index >= 0 {
			at = strings.TrimSpace(fmt.Sprintf("第 %d 条 %s", se.Index+1, se.Field))
		}
		switch se.Kind {
		case fq.SourceErrLegado:
			return "暂不支持 Legado（阅读）书源，只支持 MyFanqie 的 JSON / 正则书源"
		case fq.SourceErrSyntax:
			return fmt.Sprintf("JSON 语法错误：第 %d 行第 %d 列", se.Line, se.Col)
		case fq.SourceErrVersion:
			return fmt.Sprintf("不支持的书源版本：%d", se.Version)
		case fq.SourceErrSSRF:
			return "书源地址不安全：只允许公开的 http(s) 地址"
		case fq.SourceErrLimit:
			return "书源超出体积或数量上限"
		}
		return fmt.Sprintf("书源字段无效：%s（%s）", at, se.Reason)
	}
	switch {
	case errors.Is(err, fq.ErrPayloadTooLarge):
		return "书源超出体积或数量上限"
	case errors.Is(err, fq.ErrNotFound):
		return "链接返回 404，没有找到书源"
	case errors.Is(err, context.DeadlineExceeded):
		return "下载书源超时"
	}
	return "导入书源失败：" + strings.TrimPrefix(err.Error(), "fq: ")
}

// listed is whether books of the source show here: 番茄's own, those imported
// from files, and the custom sources'. Their IDs are fq.BookRef's.
func (f *fanqieMode) listed(sourceID string) bool {
	if sourceID == "" || sourceID == fq.BuiltinSourceID || sourceID == fq.LocalSourceID {
		return true
	}
	_, custom := f.svc.GetSource(sourceID)
	return custom
}

// sourceName is a custom source's name, "" for 番茄's own and imported books.
func (f *fanqieMode) sourceName(sourceID string) string {
	s, ok := f.svc.GetSource(sourceID)
	if !ok {
		return ""
	}
	return firstNonEmptyString(s.Name, s.ID)
}

// searchSources is a page of what the enabled custom sources find, in the
// sources' order. One that fails or takes too long finds nothing.
func (f *fanqieMode) searchSources(ctx context.Context, query string, page int) (items []fq.BookSummary, more bool) {
	sources := slices.DeleteFunc(f.svc.ListSources(), func(s fq.BookSource) bool { return !s.Enabled || s.SearchURL == "" })
	ctx, cancel := context.WithTimeout(ctx, fqSourceSearchTimeout)
	defer cancel()
	found := make([]*fq.SearchResult, len(sources))
	var wg sync.WaitGroup
	for i, s := range sources {
		wg.Go(func() { found[i], _ = f.svc.SearchSource(ctx, s.ID, query, page) })
	}
	wg.Wait()
	for i, res := range found {
		if res == nil {
			continue
		}
		for _, b := range res.Items {
			b.SourceID = sources[i].ID
			items = append(items, b)
		}
		more = more || res.HasMore && len(res.Items) > 0
	}
	return items, more
}
