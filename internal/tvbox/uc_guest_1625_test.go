package tvbox

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// UC's CDN trickles a link taken without a login unless the Referer has a
// backslash, so Play sees to it, and leaves the source's own and a signed-in
// link alone (#1625).
func TestPlayUCGuestReferer1625(t *testing.T) {
	t.Parallel()
	const guest = "https://dl-uf-zb.pds.uc.cn/a/b/c?Expires=1&x-oss-traffic-limit=503316480"
	for _, tt := range []struct {
		name, url string
		headers   map[string]string
		want      string
	}{
		{"no referer", guest, nil, `https://drive.uc.cn/\`},
		{"plain referer", guest, map[string]string{"referer": "https://drive.uc.cn/"}, `https://drive.uc.cn/\`},
		{"the source's own", guest, map[string]string{"Referer": guest + `\ `}, guest + `\ `},
		{"signed in", guest, map[string]string{"Cookie": "__puus=x", "Referer": "https://drive.uc.cn/"}, "https://drive.uc.cn/"},
		{"another CDN", "https://video.example.com/a.mkv", map[string]string{"Referer": "https://example.com/"}, "https://example.com/"},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			json.NewEncoder(w).Encode(map[string]any{"parse": 0, "url": tt.url, "header": tt.headers})
		}))
		res, err := New(Config{}).Play(t.Context(), Site{Key: "k", Name: "木偶", Type: SiteT4, API: srv.URL}, "UC免登", "id")
		srv.Close()
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		got := http.Header{}
		for k, v := range res.Headers {
			got.Add(k, v)
		}
		if refs := got.Values("Referer"); len(refs) != 1 || refs[0] != tt.want {
			t.Errorf("%s: Referer = %q, want %q", tt.name, refs, tt.want)
		}
	}
}
