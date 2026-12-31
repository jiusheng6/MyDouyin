package bili

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// #1766: Bilibili answers a login it no longer takes with code 0 and tracks up
// to 480P, the finer tiers still listed (read 2026-12-29). 最高画质 then
// played 480P, and a 1080P picked by hand went back to it at once.
func TestStaleLoginPlaysWhatAGuestGets1766(t *testing.T) {
	answer := func(ids ...int) string {
		var tracks []string
		for _, id := range ids {
			tracks = append(tracks, fmt.Sprintf(`{"id":%d,"baseUrl":"https://cdn/%d","codecid":7,"codecs":"avc1.640032","segment_base":{"initialization":"0-9","index_range":"10-99"}}`, id, id))
		}
		return fmt.Sprintf(`{"code":0,"data":{"quality":%d,"accept_quality":[120,80,64,32,16],"dash":{"video":[%s]}}}`, ids[0], strings.Join(tracks, ","))
	}
	live, guestAsks := false, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/x/frontend/finger/spi":
			_, _ = w.Write([]byte(`{"code":0,"data":{"b_3":"B3","b_4":"B4"}}`))
		case "/x/web-interface/nav":
			_, _ = w.Write([]byte(`{"code":-101,"data":{"wbi_img":{"img_url":"https://i0.hdslb.com/bfs/wbi/7cd084941338484aae1ad9425b84077c.png","sub_url":"https://i0.hdslb.com/bfs/wbi/4932caff0ff746eab6f01bf08b70ac45.png"}}}`))
		case "/x/player/playurl":
			guestAsks++
			if r.Header.Get("Cookie") != "" || r.URL.Query().Get("try_look") != "1" {
				t.Errorf("a guest's ask went out as %s with cookie %q", r.URL, r.Header.Get("Cookie"))
			}
			_, _ = w.Write([]byte(answer(80, 64, 32, 16)))
		case "/x/player/wbi/playurl":
			if !strings.Contains(r.Header.Get("Cookie"), "SESSDATA=S") {
				t.Errorf("the login's ask went out without it")
			}
			if live {
				_, _ = w.Write([]byte(answer(80, 64, 32, 16)))
			} else {
				_, _ = w.Write([]byte(answer(32, 16)))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := New(Config{HTTPClient: srv.Client(), BaseURL: srv.URL})
	c.session = Session{SESSDATA: "S", DedeUserID: "1"}

	for _, tc := range []struct{ qn, want, asks int }{
		{0, 80, 1},  // the finest there is, as a video opens
		{80, 80, 1}, // 1080P picked by hand
		{64, 64, 1},
		{32, 32, 0}, // 480P picked by hand is what the login gives
	} {
		guestAsks = 0
		pb, err := c.PlayURL(t.Context(), "BV1test000001", 1, tc.qn)
		if err != nil || pb.DASH == nil || pb.DASH.Video.ID != tc.want || guestAsks != tc.asks {
			t.Errorf("qn %d played %d (%v) after %d guest asks, want %d after %d", tc.qn, pb.Quality, err, guestAsks, tc.want, tc.asks)
		}
	}

	live, guestAsks = true, 0
	if pb, err := c.PlayURL(t.Context(), "BV1test000001", 1, 0); err != nil || pb.Quality != 80 || guestAsks != 0 {
		t.Errorf("a good login played %d (%v) after %d guest asks", pb.Quality, err, guestAsks)
	}
}
