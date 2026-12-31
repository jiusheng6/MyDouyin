package dy

import (
	"fmt"
	"net/http"
	"slices"
	"testing"
)

// 同城 (#1710) asks for its city from the top and then on, past a page with
// nothing to play, and ends rather than ask for ever.
func TestNearbyPages1710(t *testing.T) {
	t.Parallel()
	var asked []string
	c := appClient(t, func(r *http.Request, n int) (int, []byte) {
		q := r.URL.Query()
		asked = append(asked, r.URL.Path+" "+q.Get("city")+" "+q.Get("pull_type"))
		if n == 2 || n > 3 {
			return 200, []byte(`{"status_code":0,"has_more":1,"aweme_list":[]}`)
		}
		return 200, fmt.Appendf(nil, `{"status_code":0,"has_more":1,"aweme_list":[{"aweme_id":"%d","video":{"play_addr":{"url_list":["%sv"]}}}]}`, n, appPlay)
	})
	next := c.Nearby("310000")
	for _, want := range []string{"1", "3"} {
		if vs, err := next(); err != nil || len(vs) != 1 || vs[0].ID != want || vs[0].PlayURL == "" {
			t.Fatalf("page: %+v, %v; want video %s", vs, err, want)
		}
	}
	const path = "/aweme/v1/nearby/feed/ 310000 "
	if want := []string{path + "1", path + "2", path + "2"}; !slices.Equal(asked, want) {
		t.Fatalf("asked %q, want %q", asked, want)
	}
	if vs, err := next(); err != nil || len(vs) != 0 || len(asked) != 3+appFeedEmptyPages {
		t.Fatalf("empty pages: %d videos, %v, after %d requests", len(vs), err, len(asked))
	}
}
