//go:build windows

package media

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/egoist/mygo/audio"
)

// Music plays standalone audio, live radio, or a loop in a 图文 post's music.
// Both players read the same loopback route with the CDN's headers.
type Music struct {
	musicBackend
	release func()
	group   *playbackGroup
	once    sync.Once
}

type musicBackend interface {
	Play()
	Pause()
	Playing() bool
	Position() time.Duration
	Duration() time.Duration
	Seek(time.Duration)
	SetSpeed(float64)
	SetMuted(bool)
	SetVolume(float64)
	SetLoudnessNorm(bool)
	Ended() bool
	Err() error
	Close()
}

// OpenMusic opens the music at source paused at start. It loops over
// [start, end), end 0 or before start meaning to its end. Play starts it.
func OpenMusic(ctx context.Context, source string, opts StreamOptions, start, end time.Duration) (*Music, error) {
	return openAudio(ctx, source, opts, true, true, start, end)
}

func OpenAudio(ctx context.Context, source string, opts StreamOptions) (*Music, error) {
	return openAudio(ctx, source, opts, true, false, 0, 0)
}

// OpenLiveAudio opens a live audio stream using vod=false so the loopback proxy
// skips VOD head preflight buffering.
func OpenLiveAudio(ctx context.Context, source string, opts StreamOptions) (*Music, error) {
	return openAudio(ctx, source, opts, false, false, 0, 0)
}

func openAudio(ctx context.Context, source string, opts StreamOptions, vod, loop bool, start, end time.Duration) (*Music, error) {
	ctx, finish := playback.opening(ctx)
	if finish == nil {
		return nil, context.Canceled
	}
	defer finish()
	if source == "" {
		return nil, errors.New("media: empty music address")
	}
	// Audio-only players always need the original sound in this route.
	opts.SplitAudio, opts.SplitMP4Audio = false, false
	proxyURL, release, err := localProxy.registerOptions(ctx, source, opts, vod)
	if err != nil {
		return nil, err
	}
	var mpvErr error
	if MPVEnabled() {
		var vp *MPVPlayer
		vp, mpvErr = openMPVPlayer(ctx, proxyURL, true, vod)
		if mpvErr == nil {
			return trackMusic(ctx, newMPVMusic(vp, opts, vod, loop, start, end), release)
		}
		if ctx.Err() != nil {
			release()
			return nil, ctx.Err()
		}
	}
	ensureMTAAnchor()
	stop := context.AfterFunc(ctx, release)
	var (
		dec audioSource
		dur time.Duration
	)
	if vod && !loop {
		dec, dur = openIndexedSound(ctx, proxyURL)
	}
	if dec == nil {
		dec, dur, err = openSoundDecoder(proxyURL)
	}
	stop()
	if err != nil {
		release()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if mpvErr != nil {
			return nil, errors.Join(mpvErr, err)
		}
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		release()
		dec.Close()
		return nil, err
	}
	norm := &atomic.Bool{}
	norm.Store(opts.LoudnessNorm)
	proc := NewLoudnessProcessor()
	proc.Reset(float64(dec.SampleRate()), 2, opts.Loudness)
	boost := &softBoost{}
	p := newAudioPlayer(&levelledAudio{audioSource: dec, proc: proc, on: norm}, boost)
	m := &pcmMusic{Player: p, norm: norm, boost: boost, vol: 1}
	if loop {
		start, end = musicLoopRange(start, end, dur)
		p.SetLoopRange(start, end)
		if start > 0 {
			p.Seek(start)
		}
	} else {
		p.SetLoop(false)
		p.SetPreservesPitch(true)
		p.OnEnd(func() { m.ended.Store(true) })
	}
	m.apply()
	return trackMusic(ctx, m, release)
}

func trackMusic(ctx context.Context, player musicBackend, release func()) (*Music, error) {
	m := &Music{musicBackend: player, release: release, group: playback}
	err := ctx.Err()
	if err == nil {
		if m.group.add(m, m.Close) {
			return m, nil
		}
		err = context.Canceled
	}
	m.group = nil
	m.Close()
	return nil, err
}

func musicLoopRange(start, end, duration time.Duration) (time.Duration, time.Duration) {
	start = max(0, start)
	if duration > 0 && start >= duration {
		return 0, 0
	}
	if end <= start || duration > 0 && end >= duration {
		end = 0
	}
	return start, end
}

// The audio-only worker uses Live's controls and loudness meter. No video
// view calls Sync for it, so service the meter even with the window hidden.
type mpvMusic struct {
	*Live
	player *MPVPlayer
	stop   chan struct{}
}

func newMPVMusic(vp *MPVPlayer, opts StreamOptions, vod, loop bool, start, end time.Duration) *mpvMusic {
	m := &mpvMusic{Live: newLive(vp, nil, vod, opts), player: vp}
	m.SetMuted(false)
	m.loop = loop
	duration := vp.Duration()
	if loop {
		start, end = musicLoopRange(start, end, duration)
		vp.SetLoopRange(start, end)
		if start > 0 {
			vp.Seek(start)
		}
	}
	// The duration of some audio tracks becomes known just after opening.
	// Finish a loop from a non-zero start to EOF once its end is known.
	waitForEnd := loop && start > 0 && end == 0 && duration == 0
	needsMeter := !opts.Loudness.Valid
	if needsMeter || waitForEnd {
		m.stop = make(chan struct{})
		playback.jobs.Go(func() {
			tick := time.NewTicker(meterEvery)
			defer tick.Stop()
			for {
				select {
				case <-m.stop:
					return
				case <-tick.C:
					if waitForEnd && vp.Duration() > 0 {
						vp.SetLoopRange(start, 0)
						waitForEnd = false
					}
					if needsMeter {
						m.Sync()
					} else if !waitForEnd {
						return
					}
				}
			}
		})
	}
	return m
}

func (m *mpvMusic) Playing() bool         { return m.player.Playing() }
func (m *mpvMusic) Err() error            { return m.player.Err() }
func (m *mpvMusic) Ended() bool           { return !m.loop && m.player.Ended() }
func (m *mpvMusic) Seek(at time.Duration) { m.player.Seek(at) }
func (m *mpvMusic) Close() {
	if m.stop != nil {
		close(m.stop)
	}
	m.Live.Close()
}

// pcmMusic plays audio decoded by IMFSourceReader when libmpv is unavailable
// or could not open the stream.
type pcmMusic struct {
	*audio.Player
	norm  *atomic.Bool // 音量均衡, read by the decoder ahead of the player
	boost *softBoost   // the volume over 1 (#922)
	ended atomic.Bool
	mu    sync.Mutex
	vol   float64
	muted bool
}

// openIndexedSound opens the sound of a fragmented MP4 at proxyURL from its
// segment index (indexSound), or returns nil where it has none or does not
// play that way.
func openIndexedSound(ctx context.Context, proxyURL string) (audioSource, time.Duration) {
	route := localProxy.routeOf(proxyURL)
	if route == nil || route.indexSound(ctx) != nil {
		return nil, 0
	}
	dec := &indexedSound{splitDecoder: &splitDecoder{split: route.sound, base: proxyURL[:strings.LastIndexByte(proxyURL, '/')+1] + "audio.ts"}}
	if err := dec.prime(); err != nil {
		log.Printf("media: the sound does not play from its index: %v", err)
		dec.Close()
		return nil, 0
	}
	return dec, route.sound.length()
}

// indexedSound is the splitDecoder of a sound played alone: with no picture
// to follow, it tells audio.ts itself how far it has come, which is fetched no
// further than splitAhead past that.
type indexedSound struct {
	*splitDecoder
	at int64 // the frame Read gives next; the player's decoder goroutine has it
}

func (s *indexedSound) SetPosition(frame int64) error {
	s.at = frame
	s.split.setPlayhead(time.Duration(frame) * time.Second / sampleRate)
	return s.splitDecoder.SetPosition(frame)
}

func (s *indexedSound) Read(samples []float32) (int, error) {
	n, err := s.splitDecoder.Read(samples)
	s.at += int64(n / 2)
	s.split.setPlayhead(time.Duration(s.at) * time.Second / sampleRate)
	return n, err
}

// openSoundDecoder opens source's sound as openAudioDecoder does, or in Go
// where Windows has no decoder for it: Opus in MP4, as Fanqie's AI reading
// is (#984). It returns the decoder and how long the sound lasts.
func openSoundDecoder(source string) (audioSource, time.Duration, error) {
	dec, err := openAudioDecoder(source)
	if err == nil {
		return dec, dec.f.Duration, nil
	}
	if !sourceReaderRejection(err) {
		return nil, 0, err
	}
	soft, serr := openMP4Audio(http.DefaultClient, source)
	if serr != nil {
		return nil, 0, fmt.Errorf("%w; in Go: %w", err, serr)
	}
	log.Printf("media: Windows has no decoder for the sound (%v), decoding it in Go", err)
	return soft, time.Duration(soft.Len()) * time.Second / time.Duration(soft.SampleRate()), nil
}

// openAudioDecoder opens source's first audio stream as float32 48 kHz
// stereo, reading its length, so that the player's first Read does not wait
// for the network.
func openAudioDecoder(source string) (*AudioDecoder, error) {
	return openAudioReader(source, func() (uintptr, error) { return createSourceReader(source, false) })
}

// openAudioReader is openAudioDecoder on the Source Reader create returns.
func openAudioReader(source string, create func() (uintptr, error)) (*AudioDecoder, error) {
	leave, err := enterMediaCOM()
	if err != nil {
		return nil, err
	}
	defer leave()
	reader, err := create()
	if err != nil {
		return nil, err
	}
	var amt uintptr
	hr := mfCall(reader, vtSRGetNativeMediaType, mfFirstAudioStream, 0, uintptr(unsafe.Pointer(&amt)))
	if mfFailed(hr) || amt == 0 {
		mfRelease(&reader)
		return nil, errors.New("media: the music has no audio track")
	}
	mfRelease(&amt)
	f := &File{source: source, hasAudio: true, Duration: presentationDuration(reader)}
	if err := configureAudioReader(reader); err != nil {
		mfRelease(&reader)
		return nil, err
	}
	return &AudioDecoder{f: f, reader: reader}, nil
}

// levelledAudio levels the decoded PCM toward LoudnessTargetLUFS while 音量
// 均衡 is on, as the macOS tap does AVPlayer's.
type levelledAudio struct {
	audioSource
	proc *LoudnessProcessor
	on   *atomic.Bool
}

func (l *levelledAudio) Read(samples []float32) (int, error) {
	n, err := l.audioSource.Read(samples)
	if n > 0 && l.on.Load() {
		l.proc.ProcessInterleaved(samples[:n], n/2, 2)
	}
	return n, err
}

func (m *pcmMusic) apply() {
	v := min(m.vol, 1)
	if m.muted {
		v = 0
	}
	m.Player.SetVolume(v)
	m.boost.Set(m.vol)
}

func (m *pcmMusic) SetMuted(muted bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.muted = muted
	m.apply()
}

// SetVolume sets the music's sound, from 0 to MaxVolumeBoost: the player's
// volume to 1, its boost the rest.
func (m *pcmMusic) SetVolume(v float64) {
	if math.IsNaN(v) {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.vol = clamp(v, 0, MaxVolumeBoost)
	m.apply()
}

func (m *pcmMusic) SetLoudnessNorm(on bool) { m.norm.Store(on) }
func (m *pcmMusic) Ended() bool             { return m.ended.Load() }

func (m *pcmMusic) Seek(at time.Duration) {
	m.Player.Seek(max(0, at))
	m.ended.Store(false)
}

func (m *pcmMusic) SetSpeed(rate float64) {
	if rate <= 0 || math.IsNaN(rate) || math.IsInf(rate, 0) {
		return
	}
	m.Player.SetPreservesPitch(true)
	m.Player.SetSpeed(rate)
}

// Err is why the music stopped: mygo/audio's output failing, nil otherwise.
func (m *pcmMusic) Err() error { return audio.Err() }

// Close stops the music and frees its decoder and proxy route. A nil Music
// has nothing to close.
func (m *Music) Close() {
	if m == nil {
		return
	}
	m.once.Do(func() {
		m.release()
		m.musicBackend.Close()
		if m.group != nil {
			m.group.done(m)
		}
	})
}
