package yt

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// The web account's home is YouTube's own: a refresh gives its first page as
// YouTube orders it, its pages follow its own tokens, and its end is the end,
// not a random video's related ones. Each request names the language and
// region picked, and no region while that is 自动 (#1863).
func TestWebHomeIsYouTubesOwn(t *testing.T) {
	card := func(id string) string {
		return `{"videoRenderer":{"videoId":"` + id + `","title":{"runs":[{"text":"` + id + `"}]}}}`
	}
	first := []string{"aaaaaaaaaa1", "aaaaaaaaaa2", "aaaaaaaaaa3", "aaaaaaaaaa4", "aaaaaaaaaa5", "aaaaaaaaaa6"}
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Continuation string
			Context      struct{ Client struct{ HL, GL string } }
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &b)
		if r.URL.Path != "/youtubei/v1/browse" { // the avatars' own requests
			_, _ = io.WriteString(w, `{}`)
			return
		}
		asked = append(asked, b.Continuation+"|"+b.Context.Client.HL+"|"+b.Context.Client.GL)
		if b.Continuation == "k2" {
			_, _ = io.WriteString(w, `{"contents":[`+card("bbbbbbbbbb1")+`]}`)
			return
		}
		var cards []string
		for _, id := range first {
			cards = append(cards, card(id))
		}
		_, _ = io.WriteString(w, `{"contents":[`+strings.Join(cards, ",")+`,{"continuationItemRenderer":{"continuationEndpoint":{"continuationCommand":{"token":"k2"}}}}]}`)
	}))
	defer srv.Close()
	lang, region := "", ""
	c := New(Config{PureWeb: true, ProfileDir: t.TempDir(), BaseURL: srv.URL, HTTPClient: srv.Client(), WebCookies: pureWebCookieFn,
		Locale: func() (string, string) { return lang, region }})

	for range 2 { // opened, then refreshed after scrolling to the end
		p, err := c.Home(t.Context(), "")
		if err != nil || !slices.Equal(videoIDs(p.Items), first) || p.Continuation != "k2" {
			t.Fatalf("home = %v then %q, %v", videoIDs(p.Items), p.Continuation, err)
		}
		p, err = c.Home(t.Context(), p.Continuation)
		if err != nil || !slices.Equal(videoIDs(p.Items), []string{"bbbbbbbbbb1"}) || p.HasMore || p.Continuation != "" {
			t.Fatalf("last page = %v then %q, %v", videoIDs(p.Items), p.Continuation, err)
		}
		lang, region = "ja", "JP"
	}
	if want := []string{"|zh-CN|", "k2|zh-CN|", "|ja|JP", "k2|ja|JP"}; !slices.Equal(asked, want) {
		t.Fatalf("asked %q, want %q", asked, want)
	}
}
