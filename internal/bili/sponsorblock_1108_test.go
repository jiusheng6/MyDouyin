package bili

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// #1108: bsbsb.top, shut down, redirects its API to a plain "Service
// unavailable"; 测试连接 and the player name a stopped service, not a typo.
func TestSponsorClientStoppedServer(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/segment-service-unavailable-v1.txt" {
			w.Header().Set("Content-Type", "text/plain")
			io.WriteString(w, "Service unavailable")
			return
		}
		http.Redirect(w, r, "/segment-service-unavailable-v1.txt", http.StatusFound)
	}))
	defer srv.Close()
	c := &SponsorClient{HTTP: srv.Client()}
	_, err := c.Segments(context.Background(), srv.URL, "BV1bY4y1v7Mb")
	cerr := c.Check(context.Background(), srv.URL)
	if !errors.Is(err, errNotSponsorServer) || !errors.Is(cerr, errNotSponsorServer) {
		t.Fatalf("segments %v, 测试连接 %v", err, cerr)
	}
}
