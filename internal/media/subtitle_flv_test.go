//go:build (darwin && !ios) || windows || (linux && !android && !mydouyin_web)

package media

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/iotest"
	"time"
)

func TestSubtitleDirectFLVSharesPlayback(t *testing.T) {
	requireSubtitleDecoder(t)
	for _, tc := range []struct {
		file  string
		chunk time.Duration
	}{
		{"avc_aac.flv", 4500 * time.Millisecond}, // eight-second fixture
		{"hevc_aac.flv", 2 * time.Second},
		{"avc_mp3.flv", 2 * time.Second},
	} {
		t.Run(tc.file, func(t *testing.T) {
			testSubtitleDirectFLV(t, readFLVFixture(t, tc.file), tc.chunk)
		})
	}
}

func testSubtitleDirectFLV(t *testing.T, flv []byte, liveChunk time.Duration) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	calls := 0
	p := &streamProxy{addr: "127.0.0.1:10123", routes: make(map[string]*proxyRoute)}
	p.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"video/x-flv"}}, Request: r,
			Body: io.NopCloser(iotest.OneByteReader(bytes.NewReader(flv))), ContentLength: -1}, nil
	})}
	url, release, err := p.registerOptions(ctx, "https://fixture.invalid/live", StreamOptions{directLiveFLV: true}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	// Share the active route without starting a listener.
	for token, route := range p.routes {
		localProxy.mu.Lock()
		localProxy.routes[token] = route
		localProxy.mu.Unlock()
		defer func() { localProxy.mu.Lock(); delete(localProxy.routes, token); localProxy.mu.Unlock() }()
	}
	play := func() {
		w := httptest.NewRecorder()
		p.ServeHTTP(w, httptest.NewRequest(http.MethodGet, url, nil))
		if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), flv) {
			t.Fatalf("playback changed: %d, %d bytes", w.Code, w.Body.Len())
		}
	}
	open := func() *SubtitleAudio {
		a, err := OpenSubtitleAudio(ctx, subtitleTestPlayback{url}, "", StreamOptions{}, true)
		if err != nil {
			t.Fatal(err)
		}
		if a.flv == nil {
			t.Fatal("subtitle session bypassed playback")
		}
		return a
	}
	play()
	a := open()
	chunk, err := a.Read(ctx, time.Second, liveChunk)
	if err != nil || chunk.End != time.Second+liveChunk || len(chunk.Samples) != int(liveChunk/pcmTick) {
		t.Fatalf("live chunk: %v..%v, %d samples, %v", chunk.Start, chunk.End, len(chunk.Samples), err)
	}
	a.Close()
	a = open()
	defer a.Close()
	assertSubtitlePCM(t, a, ctx, 2*time.Second)
	if calls != 1 {
		t.Fatalf("subtitle toggles used %d upstream requests", calls)
	}
	play()
	assertSubtitlePCM(t, a, ctx, 3*time.Second)
	if calls != 2 {
		t.Fatalf("reconnect used %d upstream requests", calls)
	}
}

func TestSubtitleDirectFLVPartialAndMalformed(t *testing.T) {
	tap := &flvAudioTap{ctx: t.Context()}
	data := append([]byte("FLV\x01\x05\x00\x00\x00\x09\x00\x00\x00\x00"),
		8, 0, 0, 2, 0, 0, 0, 0, 0, 0, 0, 0xaf, 0, 0, 0, 0, 13)
	body := tap.watch(io.NopCloser(bytes.NewReader(data)))
	defer body.Close()
	got, err := io.ReadAll(body)
	if err != nil || !bytes.Equal(got, data) || tap.track.Load() != nil {
		t.Fatal("truncated AAC config interfered with playback")
	}
	ctx, cancel := context.WithCancel(t.Context())
	s := &subtitleFLV{tap: tap}
	done := make(chan error, 1)
	go func() { _, err := s.read(ctx, 0, time.Second); done <- err }()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("unexpected read result: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("reader did not stop")
	}
}

func TestSubtitleDirectFLVClockAndBounds(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	tap := &flvAudioTap{ctx: ctx}
	r := &flvAudioReader{tap: tap}
	r.d.audio = &InitTrackMeta{Codec: "aac", SampleRateIndex: 4, ChannelConfig: 2}
	start := ^uint32(0) - 100
	for i := range 2048 {
		r.publish(start+uint32(i*23), []byte{1})
	}
	track := tap.track.Load()
	if track.latest.Load().at != 2047*23*time.Millisecond {
		t.Fatal("timestamp wrap")
	}
	s := &subtitleFLV{tap: tap}
	packets := s.window(track, 42*time.Second, time.Second)
	if len(packets) < 42 || len(packets) > 55 {
		t.Fatalf("retained %d frames", len(packets))
	}
	r.publish(1, []byte{1})
	if tap.track.Load() == track {
		t.Fatal("reset clock was ignored")
	}
	cancel()
	if _, err := s.read(t.Context(), time.Minute, time.Second); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation: %v", err)
	}
}
