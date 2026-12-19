package pandalive

import (
	"fmt"
	"net/http"
	"testing"
)

func TestPandaProfileDoesNotJoinRoom(t *testing.T) {
	const example = `{"result":true,"bjInfo":{"id":"%s","idx":"42","nick":"별","fanCnt":123,"scoreBookmark":345,"thumbUrl":"https://cdn.pandalive.co.kr/p.jpg","channelDesc":"Hello"},"media":{"userIdx":42,"userId":"host","title":"Music","type":"fan","isLive":true,"onAirType":"rec","user":10}}`
	id := "host"
	p := NewProvider(&http.Client{Transport: transport(func(r *http.Request) *http.Response {
		if r.URL.Path != "/v1/member/bj" || r.FormValue("userId") != "host" || r.FormValue("info") != "media fanGrade" {
			t.Fatalf("unexpected request %s", r.URL.Path)
		}
		return reply(fmt.Sprintf(example, id))
	})})
	got, err := p.Profile(t.Context(), "host")
	if err != nil || got.Nick != "별" || !got.Replay || !got.Live || got.Kind != "fan" || got.Fans == nil || *got.Fans != 123 || got.Bookmarks == nil || *got.Bookmarks != 345 || got.About != "Hello" || got.Avatar == "" {
		t.Fatal("missing creator metadata", err)
	}
	id = "other"
	if _, err = p.Profile(t.Context(), "host"); err == nil {
		t.Fatal("accepted mismatched creator")
	}
}
