package plugin

import (
	"net/http"
	"net/url"
	"testing"
)

// Every option advertised by the installed plugin must reach the search page
// intact, including when the desktop reads it through the browser.
func TestHanimeCatalogOptions(t *testing.T) {
	var got url.Values
	inst := hanimeInstance(t, func(r *http.Request) (int, string) {
		if r.URL.Path != "/search" || !HanimePageAllowed(r.URL) {
			t.Errorf("unexpected catalog URL %s", r.URL)
		}
		got = r.URL.Query()
		return 200, `<div class="content-padding-new">沒有符合的影片</div>`
	})
	groups := inst.Manifest().CatalogFilters
	if len(groups) != 2 || groups[0].Key != "genre" || groups[1].Key != "sort" {
		t.Fatalf("catalog filters = %+v", groups)
	}
	for _, group := range groups {
		if len(group.Options) < 2 || group.Options[0].Value != "" {
			t.Fatalf("missing default or options for %q", group.Key)
		}
		for _, option := range group.Options {
			q := BrowseQuery{Filters: map[string]string{group.Key: option.Value}}
			got = nil
			pg, err := inst.BrowseCatalog(t.Context(), q)
			if err != nil || pg.Page != 1 || len(pg.Cards) != 0 || pg.HasMore {
				t.Fatalf("empty catalog for %q: %+v, %v", option.Label, pg, err)
			}
			want := url.Values{"page": {"1"}}
			if option.Value != "" {
				want.Set(group.Key, option.Value)
			}
			if got.Encode() != want.Encode() {
				t.Errorf("%q: query = %v, want %v", option.Label, got, want)
			}
		}
	}
}

func TestHanimeCatalogPagingAndReset(t *testing.T) {
	inst := hanimeInstance(t, func(r *http.Request) (int, string) {
		q := r.URL.Query()
		switch q.Get("page") {
		case "2":
			if len(q) != 4 || q.Get("genre") != "2D動畫" || q.Get("sort") != "本週排行" || q.Get("query") != "A & B" {
				t.Errorf("wrong combined filters: %v", q)
			}
			return 200, `<a href="/watch?v=11">Sample</a><a href="/search?genre=2D動畫&amp;page=3">Next</a>`
		case "1":
			if len(q) != 1 {
				t.Errorf("unrecognized filter parameters leaked: %v", q)
			}
			return 200, `<a href="/watch?v=12">Default</a>`
		}
		t.Errorf("unexpected catalog query: %v", q)
		return 400, ""
	})
	q := BrowseQuery{Genre: "2D動畫", Sort: "本週排行", Query: " A & B ", Page: 2}
	pg, err := inst.BrowseCatalog(t.Context(), q)
	if err != nil || len(pg.Cards) != 1 || pg.Cards[0].ID != "11" || pg.Page != 2 || !pg.HasMore {
		t.Fatalf("filtered catalog: %+v, %v", pg, err)
	}
	q = BrowseQuery{Genre: "MMD&sort=test", Sort: "trending", Filters: map[string]string{"other": "test"}}
	pg, err = inst.BrowseCatalog(t.Context(), q)
	if err != nil || len(pg.Cards) != 1 || pg.Cards[0].ID != "12" || pg.Page != 1 || pg.HasMore {
		t.Fatalf("default catalog: %+v, %v", pg, err)
	}
}
