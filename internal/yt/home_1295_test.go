package yt

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// A refreshed home leaves out what the last one showed and carries on from
// where it got to, rather than serving the home's first page again (#1295).
func TestHomeRefreshCarriesOn(t *testing.T) {
	// Page n holds four videos and continues to page n+1; page 1 is the
	// same every time it is asked for, as the TV home's is.
	page := func(n int) string {
		var parts []string
		for i := range 4 {
			id := fmt.Sprintf("v%02d%c%s", n, 'a'+i, strings.Repeat("x", 7))
			parts = append(parts, `{"tileRenderer":{"contentType":"TILE_CONTENT_TYPE_VIDEO","contentId":"`+id+`","onSelectCommand":{"watchEndpoint":{"videoId":"`+id+`"}},"metadata":{"tileMetadataRenderer":{"title":{"simpleText":"`+id+`"}}}}}`)
		}
		parts = append(parts, fmt.Sprintf(`{"nextContinuationData":{"continuation":"k%d"}}`, n+1))
		return `{"contents":[` + strings.Join(parts, ",") + `]}`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Continuation string }
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &b)
		n := 1
		if b.Continuation != "" {
			fmt.Sscanf(b.Continuation, "k%d", &n)
		}
		_, _ = io.WriteString(w, page(n))
	}))
	defer srv.Close()
	c := New(Config{ProfileDir: t.TempDir(), HTTPClient: srv.Client(), BaseURL: srv.URL})
	c.session.OAuth = &oauthToken{AccessToken: "test", ExpiresAt: time.Now().Add(time.Hour)}

	first, err := c.Home(t.Context(), "")
	if err != nil || len(first.Items) == 0 {
		t.Fatalf("first home = %v, %v", videoIDs(first.Items), err)
	}
	more, err := c.Home(t.Context(), first.Continuation)
	if err != nil || len(more.Items) == 0 {
		t.Fatalf("scrolled home = %v, %v", videoIDs(more.Items), err)
	}
	again, err := c.Home(t.Context(), "")
	if err != nil || len(again.Items) < homeMinCards {
		t.Fatalf("refreshed home = %v, %v", videoIDs(again.Items), err)
	}
	shown := append(videoIDs(first.Items), videoIDs(more.Items)...)
	for _, id := range videoIDs(again.Items) {
		if slices.Contains(shown, id) {
			t.Fatalf("refresh showed %s again: shown %v, refreshed %v", id, shown, videoIDs(again.Items))
		}
	}
	if want := fmt.Sprintf("v%02da", 1+len(shown)/4); videoIDs(again.Items)[0][:4] != want {
		t.Fatalf("refresh starts at %s, want the page after the furthest read (%s)", videoIDs(again.Items)[0], want)
	}
}

// The TV home sometimes ends on an empty page with no continuation; a refresh
// that reads on into one still has more to load, through related videos.
func TestHomeRefreshPastAnEmptyEnd(t *testing.T) {
	const tile = `{"tileRenderer":{"contentType":"TILE_CONTENT_TYPE_VIDEO","contentId":"aaaaaaaaaaa","onSelectCommand":{"watchEndpoint":{"videoId":"aaaaaaaaaaa"}},"metadata":{"tileMetadataRenderer":{"title":{"simpleText":"A"}}}}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if strings.Contains(string(raw), `"continuation"`) {
			_, _ = io.WriteString(w, `{"contents":[]}`)
			return
		}
		_, _ = io.WriteString(w, `{"contents":[`+tile+`,{"nextContinuationData":{"continuation":"k2"}}]}`)
	}))
	defer srv.Close()
	c := New(Config{ProfileDir: t.TempDir(), HTTPClient: srv.Client(), BaseURL: srv.URL})
	c.session.OAuth = &oauthToken{AccessToken: "test", ExpiresAt: time.Now().Add(time.Hour)}

	p, err := c.Home(t.Context(), "")
	if err != nil || len(p.Items) != 1 || !p.HasMore || !strings.HasPrefix(p.Continuation, relatedSeedPrefix) {
		t.Fatalf("home = %v, more %v at %q, %v", videoIDs(p.Items), p.HasMore, p.Continuation, err)
	}
}

func videoIDs(vs []Video) []string {
	ids := make([]string, len(vs))
	for i, v := range vs {
		ids[i] = v.ID
	}
	return ids
}
