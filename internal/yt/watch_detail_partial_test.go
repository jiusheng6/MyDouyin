package yt

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A TV answer does not stand in for the page: without the page's comments
// and related videos WatchDetail fails, and still tells the like.
func TestWatchDetailWithoutPageIsAnError(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), `"TVHTML5"`) {
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		io.WriteString(w, `{}`)
	}))
	defer srv.Close()
	c := New(Config{BaseURL: srv.URL, HTTPClient: srv.Client(), ProfileDir: filepath.Join(t.TempDir(), "p")})
	c.session.OAuth = &oauthToken{AccessToken: "test", ExpiresAt: time.Now().Add(time.Hour)}
	det, err := c.WatchDetail(t.Context(), "M7lc1UVf-VE", "", true)
	if err == nil || det.ID != "M7lc1UVf-VE" {
		t.Fatalf("got %+v, %v, want the account's part and an error", det, err)
	}
}
