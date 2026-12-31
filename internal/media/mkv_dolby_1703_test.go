package media

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Where Windows has no Dolby decoder, an MKV plays with its next audio track,
// and one with none goes to an external player rather than fail whole with
// 0xc00d5212 (#1703).
func TestMKVWithoutADolbyDecoder(t *testing.T) {
	old := systemDecodes
	systemDecodes = func(codecID string) bool { return codecID != "A_AC3" }
	defer func() { systemDecodes = old }()
	open := func(dolbyTracks int) (string, error) {
		movie := bytes.Replace(buildSyntheticMultiTrackMKV(t), []byte("A_AAC"), []byte("A_AC3"), dolbyTracks)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "video/x-matroska")
			http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(movie))
		}))
		t.Cleanup(srv.Close)
		u, release, err := localProxy.registerOptions(t.Context(), srv.URL+"/movie.mkv", StreamOptions{Client: srv.Client()}, true)
		if err == nil {
			t.Cleanup(release)
		}
		return u, err
	}

	u, err := open(1)
	if err != nil {
		t.Fatal(err)
	}
	if tracks, active, _ := MKVTracksForProxy(u); active != 3 || len(tracks) != 1 {
		t.Errorf("AC-3 before AAC: plays track %d of %+v, want the AAC one, 3", active, tracks)
	}
	if _, err := open(2); !errors.Is(err, ErrNeedsExternalPlayer) || !strings.Contains(err.Error(), "A_AC3") {
		t.Errorf("AC-3 alone: %v, want ErrNeedsExternalPlayer naming it", err)
	}
}
