package media

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// soundInit is the ftyp and moov of a fragmented AAC-LC sound, 48 kHz stereo,
// as ffmpeg's -movflags +dash writes them: Media Foundation opens no less.
var soundInit, _ = base64.StdEncoding.DecodeString("" +
	"AAAAIGZ0eXBpc281AAACAGlzbzVpc282bXA0MWRhc2gAAAK9bW9vdgAAAGxtdmhkAAAAAAAAAAAAAAAAAAC7gAAAAAAAAQAAAQAAAAAAAAAAAAAAAAEAAAAA" +
	"AAAAAAAAAAAAAAABAAAAAAAAAAAAAAAAAABAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAgAAAb90cmFrAAAAXHRraGQAAAADAAAAAAAAAAAAAAAB" +
	"AAAAAAAAAAAAAAAAAAAAAAAAAAEBAAAAAAEAAAAAAAAAAAAAAAAAAAABAAAAAAAAAAAAAAAAAABAAAAAAAAAAAAAAAAAAAFbbWRpYQAAACBtZGhkAAAAAAAA" +
	"AAAAAAAAAAC7gAAAAABVxAAAAAAALWhkbHIAAAAAAAAAAHNvdW4AAAAAAAAAAAAAAABTb3VuZEhhbmRsZXIAAAABBm1pbmYAAAAQc21oZAAAAAAAAAAAAAAA" +
	"JGRpbmYAAAAcZHJlZgAAAAAAAAABAAAADHVybCAAAAABAAAAynN0YmwAAAB+c3RzZAAAAAAAAAABAAAAbm1wNGEAAAAAAAAAAQAAAAAAAAAAAAIAEAAAAAC7" +
	"gAAAAAAANmVzZHMAAAAAA4CAgCUAAQAEgICAF0AVAAAAAAD6AAAA+gAFgICABRGQVuUABoCAgAECAAAAFGJ0cnQAAAAAAAD6AAAA+gAAAAAQc3R0cwAAAAAA" +
	"AAAAAAAAEHN0c2MAAAAAAAAAAAAAABRzdHN6AAAAAAAAAAAAAAAAAAAAEHN0Y28AAAAAAAAAAAAAAChtdmV4AAAAIHRyZXgAAAAAAAAAAQAAAAEAAAAAAAAA" +
	"AAAAAAAAAABidWR0YQAAAFptZXRhAAAAAAAAACFoZGxyAAAAAAAAAABtZGlyYXBwbAAAAAAAAAAAAAAAAC1pbHN0AAAAJal0b28AAAAdZGF0YQAAAAEAAAAA" +
	"TGF2ZjYzLjE2LjEwMA==")

// silentAACFrame is a frame of silence, AAC-LC stereo, filled up to some
// 200 kbit/s by fill elements of 268 bytes before it.
func silentAACFrame() []byte {
	bits := strings.Repeat("110"+"1111"+"11111110"+strings.Repeat("0", 268*8), 2)
	for _, b := range []byte{0x21, 0x10, 0x04, 0x60, 0x8c, 0x1c} {
		bits += fmt.Sprintf("%08b", b)
	}
	out := make([]byte, (len(bits)+7)/8)
	for i, c := range bits {
		if c == '1' {
			out[i/8] |= 0x80 >> (i % 8)
		}
	}
	return out
}

// withMFHD puts the movie fragment header, which Media Foundation needs, in a
// fragment of makeSynthFragment's.
func withMFHD(frag []byte, seq uint32) []byte {
	mfhd := dashFullBox("mfhd", 0, 0, binary.BigEndian.AppendUint32(nil, seq))
	out := slices.Insert(bytes.Clone(frag), 8, mfhd...)
	grow := func(at int) {
		binary.BigEndian.PutUint32(out[at:], binary.BigEndian.Uint32(out[at:])+uint32(len(mfhd)))
	}
	grow(0)                                            // moof's size
	grow(bytes.Index(out, []byte("trun")) + 4 + 4 + 4) // trun's data_offset
	return out
}

// synthSoundFile is n fragments of silence, each 240 frames of 1024 at 48 kHz
// (5.12 s), with their sidx: as B 站's.
func synthSoundFile(n int) []byte {
	samples, frame := make([]synthSample, 240), silentAACFrame()
	for i := range samples {
		samples[i] = synthSample{dur: 1024, data: frame}
	}
	var media bytes.Buffer
	refs := make([]struct{ size, dur uint32 }, n)
	for i := range refs {
		seg := withMFHD(makeSynthFragment(1, uint64(i*240*1024), samples), uint32(i+1))
		refs[i].size, refs[i].dur = uint32(len(seg)), 240*1024
		media.Write(seg)
	}
	head := append(bytes.Clone(soundInit), makeSynthSIDX(1, 48000, 0, 0, refs)...)
	return append(head, media.Bytes()...)
}

// soundCDN serves file and notes the ranges asked for. A slow one answers
// after 100 ms, at 1 MB/s.
type soundCDN struct {
	*httptest.Server
	mu     sync.Mutex
	ranges []string
}

func newSoundCDN(t *testing.T, file []byte, slow bool) *soundCDN {
	t.Helper()
	c := &soundCDN{}
	c.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		c.ranges = append(c.ranges, r.Header.Get("Range"))
		c.mu.Unlock()
		w.Header().Set("Content-Type", "audio/mp4")
		if slow {
			time.Sleep(100 * time.Millisecond)
			w = slowSoundWriter{w}
		}
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(file))
	}))
	t.Cleanup(c.Close)
	return c
}

type slowSoundWriter struct{ http.ResponseWriter }

func (w slowSoundWriter) Write(b []byte) (n int, err error) {
	for chunk := range slices.Chunk(b, 10<<10) {
		time.Sleep(10 * time.Millisecond)
		m, err := w.ResponseWriter.Write(chunk)
		if n += m; err != nil {
			return n, err
		}
	}
	return n, nil
}

func (c *soundCDN) asked() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.ranges...)
}

// #2033: the sound of a DASH stream played alone starts at the fragment sought,
// not through the ones before it.
func TestIndexedSoundStartsAtTheFragmentSought2033(t *testing.T) {
	file := synthSoundFile(60)
	cdn := newSoundCDN(t, file, false)
	proxy := &streamProxy{routes: map[string]*proxyRoute{}, client: cdn.Client()}
	u, release, err := proxy.registerOptions(context.Background(), cdn.URL+"/a.m4s", StreamOptions{Client: cdn.Client()}, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	route := proxy.routeOf(u)
	if err := route.indexSound(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := len(cdn.asked()); n != 1 {
		t.Fatalf("the head was asked for %d times: %q", n, cdn.asked())
	}
	plan := route.sound
	i, at := plan.locate(290 * time.Second)
	if want := 56 * 5120 * time.Millisecond; i != 56 || (at-want).Abs() > time.Millisecond {
		t.Fatalf("locate(290s) = %d, %v; want 56, %v", i, at, want)
	}
	plan.setPlayhead(at)
	code, ts := httpGetRange(t, fmt.Sprintf("%saudio.ts?from=%d", u[:strings.LastIndexByte(u, '/')+1], i), "")
	if code != http.StatusOK {
		t.Fatalf("audio.ts: status %d", code)
	}
	pts, frames := audioTSFrames(t, ts)
	if want := tsBasePTS90k + int64(at*90000/time.Second); (pts-want) > 1 || (want-pts) > 1 || len(frames) != 4*240 {
		t.Fatalf("audio.ts begins at PTS %d with %d frames, want %d with %d", pts, len(frames), want, 4*240)
	}
	first := fmt.Sprintf("bytes=%d-", plan.audio.sidx.Refs[i].Offset)
	if got := cdn.asked()[1]; !strings.HasPrefix(got, first) {
		t.Fatalf("the first range asked for is %s, want %s…", got, first)
	}
}

// A sound without a segment index plays as the plain file, asking for no more.
func TestIndexSoundLeavesPlainFilesAlone2033(t *testing.T) {
	file := append(bytes.Clone(soundInit), dashBox("mdat", make([]byte, 300<<10))...)
	cdn := newSoundCDN(t, file, false)
	proxy := &streamProxy{routes: map[string]*proxyRoute{}, client: cdn.Client()}
	u, release, err := proxy.registerOptions(context.Background(), cdn.URL+"/a.m4a", StreamOptions{Client: cdn.Client()}, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	if route := proxy.routeOf(u); route.indexSound(context.Background()) == nil || route.sound != nil {
		t.Fatal("a file without sidx was indexed")
	}
	if n := len(cdn.asked()); n != 1 {
		t.Fatalf("asked the CDN %d times, want once", n)
	}
}
