package media

import (
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStreamProxyWrappedHLS(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		switch r.URL.Path {
		case "/master.png":
			io.WriteString(w, base64.StdEncoding.EncodeToString([]byte("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=500000\nchild.png\n")))
		case "/child.png":
			io.WriteString(w, base64.StdEncoding.EncodeToString([]byte("#EXTM3U\n#EXTINF:3,\nframe.png\n#EXT-X-ENDLIST\n")))
		case "/frame.png":
			if r.Header.Get("Range") != "" {
				http.Error(w, "unexpected range on wrapper", http.StatusRequestedRangeNotSatisfiable)
				return
			}
			io.WriteString(w, "PNGabcdef")
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	opts := StreamOptions{ResponseTransform: &ResponseTransform{
		Manifest: &ResponseBodyTransform{Encoding: "base64"},
		Segment:  &ResponseBodyTransform{StripPrefix: []byte("PNG"), ContentType: "video/mp2t"},
	}}
	u, release, err := localProxy.registerOptions(t.Context(), upstream.URL+"/master.png", opts, true)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	for range 2 {
		res, err := http.Get(u)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		_, url, ok := strings.Cut(string(body), "\nhttp://")
		if err != nil || !ok || res.Header.Get("Content-Type") != "application/vnd.apple.mpegurl" {
			t.Fatalf("invalid playlist %q: %v", body, err)
		}
		path, _, _ := strings.Cut(url, "\n")
		u = "http://" + path
	}
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Range", "bytes=1-3")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != 206 || res.Header.Get("Content-Range") != "bytes 1-3/6" || res.Header.Get("Content-Type") != "video/mp2t" || string(body) != "bcd" {
		t.Fatalf("segment: %s %v %q: %v", res.Status, res.Header, body, err)
	}
}
