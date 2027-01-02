package plugin

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// 「我」 has a tab for each album of 收藏, all of them however many pages they
// come in, and a tab's notes are the album's, page by page (#1932).
func TestXHSAlbumTabsInMe1932(t *testing.T) {
	t.Parallel()
	inst := openXHSAt(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		q, data := r.URL.Query(), "{}"
		switch r.URL.Path {
		case "/api/sns/web/v2/user/me":
			data = `{"user_id":"u42","nickname":"me"}`
		case "/api/sns/web/v1/board/user":
			from, n := 0, 15
			if q.Get("page") == "2" {
				from, n = 15, 1
			}
			var boards []string
			for i := range n {
				boards = append(boards, fmt.Sprintf(`{"id":"b%d","name":"专辑%d","total":2}`, from+i, from+i))
			}
			data = `{"board_count":16,"boards":[` + strings.Join(boards, ",") + `]}`
		case "/api/sns/web/v1/board/note":
			n, more := 1, "true"
			if q.Get("cursor") == "c-"+q.Get("board_id") {
				n, more = 2, "false"
			}
			data = fmt.Sprintf(`{"has_more":%s,"cursor":"c-%s","notes":[{"note_id":"66f00000000000000000000%d","xsec_token":"T=","type":"normal","display_title":"%s 第%d页"}]}`,
				more, q.Get("board_id"), n, q.Get("board_id"), n)
		}
		_, _ = w.Write([]byte(`{"code":0,"success":true,"data":` + data + `}`))
	}))
	if err := inst.ImportCookie("a1=abc; web_session=s1"); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	chans, err := inst.Channels(ctx)
	if err != nil {
		t.Fatal(err)
	}
	me := chans[slices.IndexFunc(chans, func(c ChannelSpec) bool { return c.ID == "me" })]
	tabs := me.Filters[0].Options
	if len(tabs) != 3+16 || tabs[1].Value != "collect" || tabs[3].Label != "专辑 · 专辑0" || tabs[18].Label != "专辑 · 专辑15" {
		t.Fatalf("我 = %+v", tabs)
	}
	for page, want := range []string{"b15 第1页", "b15 第2页"} {
		pg, err := inst.BrowseCatalog(ctx, BrowseQuery{Kind: "me", Page: page + 1, Filters: map[string]string{"tab": tabs[18].Value}})
		if err != nil || len(pg.Cards) != 1 || pg.Cards[0].Title != want || pg.HasMore != (page == 0) {
			t.Fatalf("page %d = %+v, %v", page+1, pg, err)
		}
	}
}
