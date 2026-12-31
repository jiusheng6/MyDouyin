package media

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

func audPacket(nals ...[]byte) []byte {
	pes := []byte{0, 0, 1, 0xe0, 0, 0, 0x80, 0, 0}
	for _, n := range nals {
		pes = append(pes, n...)
	}
	return buildMinimalTSPacket(256, true, pes)
}

func TestAVCDelimiters(t *testing.T) {
	aud := []byte{0, 0, 0, 1, 9, 0xf0}
	short := aud[1:]
	sets := []byte{0, 0, 1, 0x67, 0x64, 1, 0, 0, 1, 0x68, 0xeb}
	slice := []byte{0, 0, 1, 0x65, 0x88}
	normal := audPacket(aud, slice, aud, slice)
	scrambled := audPacket(aud, aud, slice)
	scrambled[3] |= 0x80
	tail := audPacket(aud, aud, slice)[:170]
	input := bytes.Join([][]byte{normal, audPacket(aud, short, slice), scrambled, audPacket(aud, sets, aud, slice), tail}, nil)
	want := bytes.Join([][]byte{normal, audPacket(aud, make([]byte, len(short)), slice), scrambled, audPacket(aud, sets, make([]byte, len(aud)), slice), tail}, nil)
	for _, size := range []int{1, 187, 188, 189, 4096} {
		r := &avcTSReader{src: iotest.OneByteReader(bytes.NewReader(input))}
		var got []byte
		b := make([]byte, size)
		for {
			n, err := r.Read(b)
			got = append(got, b[:n]...)
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("wrong TS bytes for read size %d", size)
		}
	}
}

func TestAVCDelimitersProxy(t *testing.T) {
	aud := []byte{0, 0, 0, 1, 9, 0xf0}
	slice := []byte{0, 0, 1, 0x41, 0x88}
	raw := bytes.Repeat(audPacket(aud, aud, slice), 600)
	fixed := bytes.Repeat(audPacket(aud, make([]byte, len(aud)), slice), 600)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/index.m3u8" {
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			io.WriteString(w, "#EXTM3U\n#EXT-X-TARGETDURATION:5\n#EXTINF:5,\npart.ts\n")
			return
		}
		w.Header().Set("Content-Type", "video/mp2t")
		w.Write(raw)
	}))
	defer srv.Close()
	for _, pass := range []bool{false, true} {
		u, release, err := localProxy.registerOptions(t.Context(), srv.URL+"/index.m3u8", StreamOptions{passthrough: pass}, false)
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		list := strings.Split(strings.TrimSpace(string(get(t, u))), "\n")
		got := get(t, list[len(list)-1])
		want := raw
		if !pass && (runtime.GOOS == "darwin" || runtime.GOOS == "ios") {
			want = fixed
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("unexpected segment (passthrough=%v): %d bytes", pass, len(got))
		}
	}
}

// A segment served from behind a fake image header is repaired too. A list with
// keys or byte ranges, and an answer with part of a segment, go through as they
// are: what looks like a delimiter there need not be one.
func TestAVCDelimitersOnlyInWholeClearSegments(t *testing.T) {
	aud := []byte{0, 0, 0, 1, 9, 0xf0}
	slice := []byte{0, 0, 1, 0x41, 0x88}
	raw := bytes.Repeat(audPacket(aud, aud, slice), 20)
	fixed := raw
	if runtime.GOOS == "darwin" || runtime.GOOS == "ios" {
		fixed = bytes.Repeat(audPacket(aud, make([]byte, len(aud)), slice), 20)
	}
	const part = 5 * tsPacketSize
	for _, tc := range []struct {
		name, tags, ask string
		file, want      []byte
	}{
		{"behind a picture", "", "", append([]byte("\x89PNG\r\n\x1a\n picture"), raw...), fixed},
		{"encrypted", "#EXT-X-KEY:METHOD=AES-128,URI=\"key\"\n", "", raw, raw},
		{"byte range", "#EXT-X-BYTERANGE:940@0\n", "", raw, raw},
		{"part of it", "", "bytes=0-939", raw, raw[:part]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/index.m3u8" {
					w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
					io.WriteString(w, "#EXTM3U\n#EXT-X-VERSION:4\n#EXT-X-TARGETDURATION:5\n"+tc.tags+"#EXTINF:5,\npart.ts\n")
					return
				}
				w.Header().Set("Content-Type", "video/mp2t")
				http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(tc.file))
			}))
			defer srv.Close()
			u, release, err := localProxy.registerOptions(t.Context(), srv.URL+"/index.m3u8", StreamOptions{}, false)
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			list := strings.Split(strings.TrimSpace(string(get(t, u))), "\n")
			req, _ := http.NewRequest(http.MethodGet, list[len(list)-1], nil)
			if tc.ask != "" {
				req.Header.Set("Range", tc.ask)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			got, err := io.ReadAll(resp.Body)
			if err != nil || !bytes.Equal(got, tc.want) {
				t.Fatalf("HTTP %d, %d bytes (%v), want %d", resp.StatusCode, len(got), err, len(tc.want))
			}
		})
	}
}
