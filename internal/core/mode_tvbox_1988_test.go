package core

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"slices"
	"testing"

	"douyin/internal/tvbox"
)

// #1988: one dead site of a subscription answered 片库 with an error alone, and
// no site to leave it for. The error lists the sites, whether the dead one was
// picked or is the one 片库 opens on.
func TestTVBoxDeadSiteStillListsTheSites1988(t *testing.T) {
	_, do := tvbox1411(t, `{"key":"dead","name":"坏站","type":3,"api":"csp_Dead"},{"key":"ok","name":"好站","type":3,"api":"csp_Ok"}`,
		func(w http.ResponseWriter, r *http.Request) {
			var req map[string]string
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req["siteKey"] == "dead" {
				io.WriteString(w, `{"code":500,"error":"站点暂不可用"}`)
				return
			}
			io.WriteString(w, `{"code":0,"data":{"list":[{"vod_id":"1","vod_name":"三体"}]}}`)
		})
	for _, filter := range []string{"", "site=dead"} {
		var got struct{ Error Error }
		if st := do(false, "GET", "/api/v1/modes/tvbox/feed?channel=library&filter="+url.QueryEscape(filter), nil, &got); st == http.StatusOK {
			t.Fatalf("filter %q: HTTP %d, want the dead site's error", filter, st)
		}
		f := got.Error.Filters
		if len(f) != 1 || f[0].Key != "site" || !slices.Equal(f[0].Options, []FilterOption{{Value: "dead", Label: "坏站"}, {Value: "ok", Label: "好站"}}) {
			t.Errorf("filter %q: error lists %+v, want both sites", filter, f)
		}
	}
}

// #1988: MyTV had no hot words, so initials typed on a TV's nine-key pad
// matched only past searches. They are the titles 发现 lists, a few of each shelf.
func TestTVBoxHotIsWhatDiscoverLists1988(t *testing.T) {
	c := startCore(t, Config{})
	a, err := c.mode(ModeTVBox)
	if err != nil {
		t.Fatal(err)
	}
	a.(*tvboxMode).discover = func(_ context.Context, cat string, _ int, _ string) ([]tvbox.DiscoverItem, bool, error) {
		switch cat {
		case "movie_hot":
			return []tvbox.DiscoverItem{{Title: "流浪地球"}, {Title: "三体"}}, true, nil
		case "tv_hot":
			return []tvbox.DiscoverItem{{Title: "三体"}, {Title: "狂飙"}}, true, nil
		}
		return nil, false, context.DeadlineExceeded
	}
	var got struct{ Hot []string }
	call(t, c, "GET", "/api/v1/search/suggest?mode=tvbox&q=", nil, &got)
	if want := []string{"流浪地球", "三体", "狂飙"}; !slices.Equal(got.Hot, want) {
		t.Errorf("hot = %v, want %v", got.Hot, want)
	}
}
