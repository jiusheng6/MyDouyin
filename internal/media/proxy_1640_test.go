package media

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
)

// A netdisk that answers 502 for a moment while the player is part way through
// a response is asked again, as one that breaks off is: the player was promised
// the whole range, and a cut one costs it its decoders (#1640).
func TestCoreProxyRidesOutGatewayErrorsMidResponse(t *testing.T) {
	fastProxyRetries(t)
	payload := mkvPayload(6 << 20)
	for _, noHeadCache := range []bool{false, true} {
		t.Run(fmt.Sprintf("noHeadCache=%v", noHeadCache), func(t *testing.T) {
			if noHeadCache {
				t.Setenv("MYDOUYIN_NO_HEAD_CACHE", "1")
			}
			const from = 1 << 20
			var bad atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				start, end, partial, ok := parseSingleByteRange(r.Header.Get("Range"), int64(len(payload)))
				if !ok || !partial {
					http.Error(w, "bad range", http.StatusRequestedRangeNotSatisfiable)
					return
				}
				// The window after the first one: longer than one fetch's own retries.
				if start == from+vodRangeWindow && bad.Add(1) <= proxyRetryMax+2 {
					http.Error(w, "bad gateway", http.StatusBadGateway)
					return
				}
				w.Header().Set("Content-Type", "video/x-matroska")
				w.Header().Set("Accept-Ranges", "bytes")
				w.Header().Set("Content-Length", strconv.FormatInt(end-start+1, 10))
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(payload)))
				w.WriteHeader(http.StatusPartialContent)
				_, _ = w.Write(payload[start : end+1])
			}))
			defer srv.Close()
			pu, release, err := ExposeCoreProxy(context.Background(), srv.URL+"/movie.mkv", StreamOptions{}, true)
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			localProxy.routeOf(pu).dropHeadRest()

			code, got, err := getRange(t, pu, from, len(payload)-1)
			if err != nil || code != http.StatusPartialContent || string(got) != string(payload[from:]) {
				t.Fatalf("status=%d len=%d want=%d err=%v", code, len(got), len(payload)-from, err)
			}
			if bad.Load() <= proxyRetryMax+2 {
				t.Fatalf("the upstream was asked %d times, the test wants its 502s used up", bad.Load())
			}
		})
	}
}
