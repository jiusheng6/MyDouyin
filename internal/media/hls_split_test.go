package media

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

// splitCDN serves testdata/ts/avc_aac.ts as each segment of a VOD playlist,
// behind a master playlist of two variants of it.
func splitCDN(t *testing.T, media string) *httptest.Server {
	t.Helper()
	seg, err := os.ReadFile("../../testdata/ts/avc_aac.ts")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/master.m3u8":
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			io.WriteString(w, "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=800000\nlow.m3u8\n#EXT-X-STREAM-INF:BANDWIDTH=2400000\nhigh.m3u8\n")
		case strings.HasSuffix(r.URL.Path, ".m3u8"):
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			io.WriteString(w, media)
		default:
			w.Write(seg)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// splitProxy registers cdn's master playlist for a split, and returns its
// URL and the route's split.
func splitProxy(t *testing.T, cdn *httptest.Server) (string, *hlsSplit) {
	t.Helper()
	old := splitAudioSupported
	splitAudioSupported = true
	t.Cleanup(func() { splitAudioSupported = old })
	proxy := &streamProxy{routes: map[string]*proxyRoute{}, client: cdn.Client()}
	u, release, err := proxy.registerOptions(context.Background(), cdn.URL+"/master.m3u8", StreamOptions{SplitAudio: true}, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	var split *hlsSplit
	for _, route := range proxy.routes {
		split = route.split
	}
	return u, split
}

var playlistURL = regexp.MustCompile(`(?m)^http\S+`)

// pidsWithPayload returns the PIDs of a TS's packets that carry payload.
func pidsWithPayload(ts []byte) map[uint16]bool {
	pids := map[uint16]bool{}
	for i := 0; i+tsPacketSize <= len(ts); i += tsPacketSize {
		if _, ok := tsPayload(ts[i : i+tsPacketSize]); ok {
			pids[binary.BigEndian.Uint16(ts[i+1:i+3])&0x1FFF] = true
		}
	}
	return pids
}

// The player gets the segments of a split stream without their sound, and
// the sound alone, every segment of it, from audio.ts (#26).
func TestSplitServesPictureAndSoundApart(t *testing.T) {
	cdn := splitCDN(t, "#EXTM3U\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-TARGETDURATION:2\n#EXTINF:2.0,\na.ts\n#EXTINF:2.0,\nb.ts\n#EXTINF:2.0,\nc.ts\n#EXT-X-ENDLIST\n")
	u, split := splitProxy(t, cdn)

	master := string(get(t, u))
	variants := playlistURL.FindAllString(master, -1)
	if len(variants) != 1 {
		t.Fatalf("master keeps %d variants, want the one of most bits:\n%s", len(variants), master)
	}
	segs := playlistURL.FindAllString(string(get(t, variants[0])), -1)
	if len(segs) != 3 {
		t.Fatalf("%d segments, want 3", len(segs))
	}

	orig, _ := os.ReadFile("../../testdata/ts/avc_aac.ts")
	video, _ := tsStreams(orig, isVideoStreamType)
	sound, _ := tsStreams(orig, isSplitSoundType)
	if len(video) != 1 || len(sound) != 1 {
		t.Fatalf("sample streams: video %v, sound %v", video, sound)
	}

	pic := get(t, segs[0])
	if s, _ := tsStreams(pic, isSplitSoundType); len(s) != 0 {
		t.Fatalf("picture segment's PMT lists sound %v", s)
	}
	if p := pidsWithPayload(pic); !p[video[0]] || p[sound[0]] {
		t.Fatalf("picture segment carries %v, want video %d and no sound %d", p, video[0], sound[0])
	}

	snd := get(t, u[:strings.LastIndexByte(u, '/')+1]+"audio.ts?from=0")
	if v, _ := tsStreams(snd, isVideoStreamType); len(v) != 0 {
		t.Fatalf("audio.ts's PMT lists video %v", v)
	}
	// Its first picture decodes at 126000 and shows at 133200; the sound
	// begins at 131130 (#1829).
	if lead := split.leadOf(0); lead != -57*time.Millisecond {
		t.Fatalf("the picture's clock begins %v after the sound, want -57ms", lead)
	}
	if p := pidsWithPayload(snd); p[video[0]] || !p[sound[0]] {
		t.Fatalf("audio.ts carries %v, want sound %d and no video %d", p, sound[0], video[0])
	}
	want := 0
	for i := 0; i+tsPacketSize <= len(orig); i += tsPacketSize {
		if binary.BigEndian.Uint16(orig[i+1:i+3])&0x1FFF == sound[0] {
			want++
		}
	}
	got := 0
	for i := 0; i+tsPacketSize <= len(snd); i += tsPacketSize {
		if binary.BigEndian.Uint16(snd[i+1:i+3])&0x1FFF == sound[0] {
			got++
		}
	}
	if got != 3*want {
		t.Fatalf("audio.ts has %d sound packets, want all 3 segments' %d", got, 3*want)
	}
}

// A stream the player must decrypt or demux itself is not split: its
// segments keep their sound.
func TestSplitLeavesOtherStreams(t *testing.T) {
	for name, media := range map[string]string{
		"DRM":  "#EXTM3U\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-KEY:METHOD=SAMPLE-AES,URI=\"k.key\"\n#EXTINF:2.0,\na.ts\n#EXT-X-ENDLIST\n",
		"fMP4": "#EXTM3U\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-MAP:URI=\"init.mp4\"\n#EXTINF:2.0,\na.ts\n#EXT-X-ENDLIST\n",
		"live": "#EXTM3U\n#EXTINF:2.0,\na.ts\n",
	} {
		t.Run(name, func(t *testing.T) {
			u, _ := splitProxy(t, splitCDN(t, media))
			variant := playlistURL.FindString(string(get(t, u)))
			seg := playlistURL.FindAllString(string(get(t, variant)), -1)
			pic := get(t, seg[len(seg)-1])
			if s, _ := tsStreams(pic, isSplitSoundType); len(s) != 1 {
				t.Fatalf("segment lost its sound: %v", s)
			}
		})
	}
}

// Once the split sound fails, restoreNative has Media Foundation play the
// same playlist with its sound: the route serves its segments whole again,
// and an audio.ts waiting for the picture to move on ends, rather than hold
// the stalled sound's read for good (#259).
func TestSplitRestoreServesSoundAgain(t *testing.T) {
	cdn := splitCDN(t, "#EXTM3U\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-TARGETDURATION:15\n#EXTINF:15.0,\na.ts\n#EXTINF:15.0,\nb.ts\n#EXTINF:15.0,\nc.ts\n#EXT-X-ENDLIST\n")
	u, split := splitProxy(t, cdn)
	segs := playlistURL.FindAllString(string(get(t, playlistURL.FindString(string(get(t, u))))), -1)
	if s, _ := tsStreams(get(t, segs[0]), isSplitSoundType); len(s) != 0 {
		t.Fatalf("split segment keeps its sound %v", s)
	}

	// With the picture at 0, audio.ts gives a and b, then waits for c.
	resp, err := http.Get(u[:strings.LastIndexByte(u, '/')+1] + "audio.ts?from=0")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	ended := make(chan error, 1)
	go func() { _, err := io.ReadAll(resp.Body); ended <- err }()
	select {
	case err := <-ended:
		t.Fatalf("audio.ts ended before c was due: %v", err)
	case <-time.After(500 * time.Millisecond):
	}

	split.restore()
	select {
	case <-ended:
	case <-time.After(2 * time.Second):
		t.Fatal("audio.ts still waits after the split ended")
	}
	if s, _ := tsStreams(get(t, segs[1]), isSplitSoundType); len(s) != 1 {
		t.Fatalf("restored segment's sound: %v", s)
	}
}

// wrappedCDN serves testdata/ts/avc_aac.ts as an ad and three segments, each
// as a site that keeps downloaders off does: encrypted with AES-128, its IV its
// place in the playlist, or behind a picture's bytes, as a byte range.
func wrappedCDN(t *testing.T, encrypted bool) (*httptest.Server, []byte) {
	t.Helper()
	ts, err := os.ReadFile("../../testdata/ts/avc_aac.ts")
	if err != nil {
		t.Fatal(err)
	}
	key := []byte("0123456789abcdef")
	block, _ := aes.NewCipher(key)
	list := "#EXTM3U\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-MEDIA-SEQUENCE:7\n"
	if encrypted {
		list += "#EXT-X-KEY:METHOD=AES-128,URI=\"k.key\"\n"
	}
	for i := range 4 {
		switch i {
		case 0:
			list += "#EXTINF:2.0,\n"
		case 1:
			list += "#EXT-X-DISCONTINUITY\n#EXTINF:30.0,\n" // the film, after the ad
		default:
			list += "#EXTINF:30.0,\n"
		}
		if !encrypted {
			list += fmt.Sprintf("#EXT-X-BYTERANGE:%d@68\n", len(ts))
		}
		list += fmt.Sprintf("%d.ts\n", i)
	}
	list += "#EXT-X-ENDLIST\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".m3u8") {
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			io.WriteString(w, list)
			return
		}
		if r.URL.Path == "/k.key" {
			w.Write(key)
			return
		}
		if !encrypted {
			http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(append(make([]byte, 68), ts...)))
			return
		}
		pad := aes.BlockSize - len(ts)%aes.BlockSize
		out := append(bytes.Clone(ts), bytes.Repeat([]byte{byte(pad)}, pad)...)
		iv := make([]byte, aes.BlockSize)
		iv[aes.BlockSize-1] = 7 + r.URL.Path[1] - '0'
		cipher.NewCBCEncrypter(block, iv).CryptBlocks(out, out)
		w.Write(out)
	}))
	t.Cleanup(srv.Close)
	return srv, ts
}

// An encrypted stream, and one of byte ranges, plays its sound apart too: the
// proxy opens the segments itself (#1634). With the ad before them dropped they
// keep their IVs, and once the split sound fails they go on whole.
func TestSplitOpensWrappedSegments(t *testing.T) {
	for name, encrypted := range map[string]bool{"AES-128": true, "byte ranges": false} {
		t.Run(name, func(t *testing.T) {
			cdn, ts := wrappedCDN(t, encrypted)
			old := splitAudioSupported
			splitAudioSupported = true
			t.Cleanup(func() { splitAudioSupported = old })
			proxy := &streamProxy{routes: map[string]*proxyRoute{}, client: cdn.Client()}
			u, release, err := proxy.registerOptions(t.Context(), cdn.URL+"/v.m3u8", StreamOptions{SplitAudio: true, FilterAds: true}, true)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(release)
			for range 2 { // the one kept from the opening, then one fetched again
				list := string(get(t, u))
				if strings.Contains(list, "#EXT-X-KEY") || strings.Contains(list, "#EXT-X-BYTERANGE") {
					t.Fatalf("the player still has to open the segments itself:\n%s", list)
				}
				segs := playlistURL.FindAllString(list, -1)
				if len(segs) != 3 {
					t.Fatalf("%d segments, want the film's 3:\n%s", len(segs), list)
				}
				for i, seg := range segs {
					if got := get(t, seg); !bytes.Equal(got, stripTS(ts, false)) {
						t.Fatalf("segment %d is not the picture alone", i)
					}
				}
			}
			base := u[:strings.LastIndexByte(u, '/')+1]
			if got := get(t, base+"audio.ts?from=2"); !bytes.Equal(got, stripTS(ts, true)) {
				t.Fatal("audio.ts is not the last segment's sound")
			}
			proxy.routeOf(u).split.restore()
			if got := get(t, playlistURL.FindString(string(get(t, u)))); !bytes.Equal(got, ts) {
				t.Fatal("a restored segment is not the whole one")
			}
		})
	}
}

// An HEVC stream, which Windows plays remuxed, plays its sound apart too: the
// fMP4 has none, nor lists any, until the split sound fails (#1634). The AI
// subtitles still hear it.
func TestSplitHEVCHasNoSoundInFMP4(t *testing.T) {
	ts, err := os.ReadFile("../../testdata/ts/hevc_aac.ts")
	if err != nil {
		t.Fatal(err)
	}
	for name, byteRange := range map[string]string{"plain": "", "byte range": fmt.Sprintf("#EXT-X-BYTERANGE:%d@68\n", len(ts))} {
		t.Run(name, func(t *testing.T) {
			cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, ".m3u8") {
					w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
					io.WriteString(w, "#EXTM3U\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXTINF:2.0,\n"+byteRange+"a.ts\n#EXT-X-ENDLIST\n")
					return
				}
				http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(append(make([]byte, 68*min(1, len(byteRange))), ts...)))
			}))
			t.Cleanup(cdn.Close)
			oldSplit, oldRemux := splitAudioSupported, enableHEVCToFMP4
			splitAudioSupported, enableHEVCToFMP4 = true, true
			t.Cleanup(func() { splitAudioSupported, enableHEVCToFMP4 = oldSplit, oldRemux })
			proxy := &streamProxy{routes: map[string]*proxyRoute{}, client: cdn.Client()}
			u, release, err := proxy.registerOptions(t.Context(), cdn.URL+"/v.m3u8", StreamOptions{SplitAudio: true}, true)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(release)
			sound := func() (listed, carried bool) {
				list := string(get(t, u))
				if !strings.Contains(list, "init.mp4") {
					t.Fatalf("not remuxed:\n%s", list)
				}
				frag := get(t, playlistURL.FindString(list))
				init := get(t, u[:strings.LastIndexByte(u, '/')+1]+"init.mp4")
				return bytes.Contains(init, []byte("soun")), bytes.Count(frag, []byte("traf")) == 2
			}
			if listed, carried := sound(); listed || carried {
				t.Fatalf("split: sound listed %v, carried %v", listed, carried)
			}
			req, _ := http.NewRequest(http.MethodGet, u, nil)
			req.Header.Set(subtitleAudioHeader, "1")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			list, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if bytes.Contains(list, []byte("init.mp4")) {
				t.Fatalf("the subtitles are given the soundless fMP4:\n%s", list)
			}
			proxy.routeOf(u).split.restore()
			if listed, carried := sound(); !listed || !carried {
				t.Fatalf("restored: sound listed %v, carried %v", listed, carried)
			}
		})
	}
}
