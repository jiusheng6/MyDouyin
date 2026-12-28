package dy

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// Douyin gives an account's own works in two halves: the web page's strategy
// has every public one, and without it come the private ones and some of the
// public. MyPosts has them all, newest first and each once, however unevenly
// the halves are paged (#1657).
func TestMyPostsHaveThePublicAndThePrivate(t *testing.T) {
	t.Parallel()
	type work struct {
		id      string
		sec     int64
		private int
		photos  bool
	}
	works := []work{{"p9", 900, 0, false}, {"s8", 800, 1, false}, {"photo7", 700, 0, true}, {"s6", 600, 1, false},
		{"s5", 500, 1, false}, {"photo4", 400, 0, true}, {"p3", 300, 0, false}, {"s2", 200, 1, false}}
	c, _ := fakeDouyin(func(r *http.Request) string {
		q := r.URL.Query()
		var before int64
		fmt.Sscan(q.Get("max_cursor"), &before)
		var list []string
		more, cursor := 0, int64(0)
		for _, w := range works {
			left := w.photos || w.id == "p3" // what the plain request leaves out
			if q.Has("publish_video_strategy_type") {
				left = w.private == 1
			}
			if left || before > 0 && w.sec >= before/1000 {
				continue
			}
			if len(list) == 2 {
				more = 1
				break
			}
			media := `"video":{"play_addr":{"url_list":["https://x/aweme/v1/play/?id=1"]}}`
			if w.photos {
				media = `"images":[{"url_list":["https://x/1.webp"]}]`
			}
			list = append(list, fmt.Sprintf(`{"aweme_id":%q,"create_time":%d,"status":{"private_status":%d},%s}`, w.id, w.sec, w.private, media))
			cursor = w.sec*1000 + 123
		}
		return fmt.Sprintf(`{"status_code":0,"has_more":%d,"max_cursor":%d,"aweme_list":[%s]}`, more, cursor, strings.Join(list, ","))
	})
	c.login.Store(&login{cookie: "sessionid=s", signedIn: true})

	next := c.MyPosts("me")
	var got, want []string
	for {
		vs, err := next()
		if err != nil {
			t.Fatal(err)
		}
		if len(vs) == 0 {
			break
		}
		for _, v := range vs {
			got = append(got, fmt.Sprint(v.ID, v.Private))
		}
	}
	for _, w := range works {
		want = append(want, fmt.Sprint(w.id, w.private == 1))
	}
	if !slices.Equal(got, want) {
		t.Fatalf("my works %v, want %v", got, want)
	}
}
