package plugin

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// A challenged GET is tried again; Cloudflare's lieu of clearance can vary
// from one request to the next. The official cf-mitigated header marks it.
func TestCloudflareChallengeRetriesIdempotentRequest(t *testing.T) {
	oldDelays := cfChallengeRetryDelays
	cfChallengeRetryDelays = []time.Duration{time.Millisecond, time.Millisecond}
	defer func() { cfChallengeRetryDelays = oldDelays }()

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) <= 2 {
			w.Header().Set("cf-mitigated", "challenge")
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, "<html>challenge</html>")
			return
		}
		_, _ = io.WriteString(w, "ok")
	}))
	defer srv.Close()

	h, err := newPluginNetHost(Manifest{ID: "cf", Network: NetworkPolicy{AllowedHosts: []string{"*"}}}, RuntimeConfig{Direct: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer h.close()

	resp, err := h.client.Get(srv.URL + "/home")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != "ok" || hits.Load() != 3 {
		t.Fatalf("status=%d body=%q hits=%d, want 200 ok after 3 requests", resp.StatusCode, body, hits.Load())
	}
}
