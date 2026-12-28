package media

import (
	"context"
	"errors"
	"fmt"
	"image"
	"math"
	"strconv"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type mpvSource struct {
	vod, youtube, relayLive bool
	softwareOnly            bool
}

func openMPVPlayer(ctx context.Context, path string, audioOnly, vod bool) (*MPVPlayer, error) {
	return openMPV(ctx, path, audioOnly, mpvSource{vod: vod})
}

// The decoder and renderer live on a private worker. Opening waits for a
// real frame (audio: playback restart) so that a failed load can fall back
// before ownership of the stream passes to the UI.
func openMPV(ctx context.Context, path string, audioOnly bool, source mpvSource) (*MPVPlayer, error) {
	return openMPVWithPolicy(ctx, path, audioOnly, source, MPVSoftwareOnly())
}

func openMPVWithPolicy(ctx context.Context, path string, audioOnly bool, source mpvSource, softwareOnly bool) (*MPVPlayer, error) {
	source.softwareOnly = !audioOnly && softwareOnly
	api := mpvLibrary()
	if api == nil {
		return nil, errors.New("libmpv: runtime unavailable")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	initial := mpvControls{paused: true, muted: true, volume: 1, speed: 1}
	p := &MPVPlayer{
		softwareOnly: source.softwareOnly, life: newMPVLifetime(), want: initial,
		wake: make(chan struct{}, 1), done: make(chan struct{}),
	}
	opened := make(chan error, 1)
	playback.jobs.Go(func() {
		defer close(p.done)
		mpvDiagf("session=%d open audio=%t vod=%t software_only=%t", p.life.id, audioOnly, source.vod, p.softwareOnly)
		s := mpvSession{mpvAPI: api, p: p, audioOnly: audioOnly, controls: initial}
		err := s.run(path, source, opened)
		p.life.finish(err)
		if !s.state.ready {
			opened <- err
		}
	})
	timer := time.NewTimer(mpvOpenTimeout(source.vod, source.youtube))
	defer timer.Stop()
	var err error
	select {
	case err = <-opened:
		if err == nil && ctx.Err() == nil {
			VideoDiagf("libmpv opened audioOnly=%v vod=%v", audioOnly, source.vod)
			return p, nil
		}
		if err == nil {
			err = ctx.Err()
		}
	case <-ctx.Done():
		err = ctx.Err()
	case <-timer.C:
		p.mu.Lock()
		d := p.status
		p.mu.Unlock()
		mpvDiagf("session=%d open_timeout codec=%s hwdec=%s size=%dx%d frames=%d cache_ms=%d buffering=%t",
			p.life.id, d.codec, d.decoder, d.width, d.height, d.pictures, d.buffered.Milliseconds(), d.buffering)
		err = errors.New("libmpv: timed out opening media")
	}
	p.Close()
	return nil, err
}

func mpvOpenTimeout(vod, youtube bool) time.Duration {
	if !vod {
		return 7 * time.Second
	}
	if youtube {
		return 30 * time.Second
	}
	return 12 * time.Second
}

type mpvSession struct {
	*mpvAPI
	p                 *MPVPlayer
	h, render         uintptr
	audioOnly         bool
	controls          mpvControls
	state             mpvStatus
	buffer            *image.RGBA
	loaded, restarted bool
	boostBase         float64 // gain in the installed filter, zero if absent
	nextReport        time.Time
}

const (
	mpvPosition = 1 + iota
	mpvDuration
	mpvEOF
	mpvCaching
	mpvCodec
	mpvBuffered
	mpvVODrops
	mpvDecoderDrops
	mpvHWDec
	mpvDemuxStart
)

func (l *Live) subtitleDemuxStart() (time.Duration, bool) {
	if l != nil {
		if p := l.MPVPlayer(); p != nil {
			s := p.state()
			return s.demuxStart, s.demuxStartKnown
		}
	}
	return 0, false
}

// Without Lua or JavaScript, libmpv omits these switches entirely.
// Ignore MPV_ERROR_OPTION_NOT_FOUND only when disabling an absent feature.
func missingScriptOption(name, value string, code int32) bool {
	return code == -5 && value == "no" && (name == "osc" || name == "ytdl" || name == "load-scripts")
}

func (source mpvSource) options(audioOnly bool) map[string]string {
	// Use only the application's controls, local file names and loopback URLs.
	// Do not run user scripts, URL handlers, or the standalone player's UI.
	options := map[string]string{
		"config": "no", "terminal": "no", "load-scripts": "no", "ytdl": "no",
		"input-default-bindings": "no", "input-vo-keyboard": "no", "osc": "no",
		"osd-level": "0", "sub-auto": "no", "audio-file-auto": "no", "audio-display": "no",
		"pause": "yes", "mute": "yes", "volume-max": "100", "idle": "yes",
		"network-timeout": "10", "demuxer-max-bytes": "32MiB", "demuxer-max-back-bytes": "8MiB",
		"cache-pause-initial": "no", "demuxer-cache-wait": "no", "video-timing-offset": "0",
	}
	if source.vod {
		options["keep-open"] = "yes"
		if source.youtube {
			// SABR may need a retry before the proxy can serve the next
			// segment. The local reader should outlast an upstream read.
			options["network-timeout"] = "60"
			options["cache"] = "yes"
			// Our SABR route already supplies an fMP4 initialization
			// segment with both track descriptions and reads ahead itself.
			options["demuxer-lavf-analyzeduration"] = "0.5"
			options["demuxer-lavf-o"] = "http_multiple=0"
			// At 30 Mbit/s, 30 seconds consumes about 107 MiB. Limit
			// read-ahead by time as well as bytes for lower bitrates.
			options["cache-secs"] = "30"
			options["demuxer-max-bytes"] = "128MiB"
			options["demuxer-max-back-bytes"] = "32MiB"
		}
	} else if source.relayLive {
		// Hold up to three 2s segments when available. Don't wait for
		// them before displaying the first frame or move the live edge.
		options["cache"] = "yes"
		options["cache-secs"] = "6"
		options["demuxer-readahead-secs"] = "6"
	} else {
		options["cache-secs"] = "2"
		options["demuxer-readahead-secs"] = "1"
	}
	if audioOnly {
		options["vid"] = "no"
	} else {
		options["vo"] = "libmpv"
		options["hwdec"] = "auto-copy"
		if source.softwareOnly {
			options["hwdec"] = "no"
		}
	}
	return options
}

func (s *mpvSession) run(path string, source mpvSource, opened chan<- error) (err error) {
	defer func() {
		// Surface a playback failure and drop frames even if the driver
		// takes a long time to finish releasing the native objects.
		s.p.closeWithError(err)
		if !s.audioOnly && s.state.ready {
			s.logStats("final", time.Since(s.p.life.started))
		}
		s.buffer = nil
		if s.render != 0 {
			s.renderFree(s.render)
		}
		if s.h != 0 {
			s.destroy(s.h)
		}
	}()
	if s.p.isClosed() {
		return context.Canceled
	}
	s.h = s.create()
	if s.h == 0 {
		return errors.New("libmpv: create failed")
	}
	for name, value := range source.options(s.audioOnly) {
		if code := s.option(s.h, name, value); code < 0 && !missingScriptOption(name, value, code) {
			return fmt.Errorf("libmpv: option %s (%d)", name, code)
		}
	}
	if code := s.init(s.h); code < 0 {
		return fmt.Errorf("libmpv: initialize (%d)", code)
	}
	if !s.audioOnly {
		mode := [3]byte{'s', 'w', 0}
		args := [...]mpvParam{{mpvRenderAPI, unsafe.Pointer(&mode[0])}, {}}
		if code := s.renderCreate(&s.render, s.h, &args[0]); code < 0 {
			s.render = 0
			return fmt.Errorf("libmpv: render context (%d)", code)
		}
	}
	for _, o := range []struct {
		id   uint64
		name string
		kind int32
	}{
		{mpvPosition, "time-pos", mpvDouble}, {mpvDuration, "duration", mpvDouble},
		{mpvEOF, "eof-reached", mpvFlag}, {mpvCaching, "paused-for-cache", mpvFlag},
	} {
		if code := s.observe(s.h, o.id, o.name, o.kind); code < 0 {
			return fmt.Errorf("libmpv: observe %s (%d)", o.name, code)
		}
	}
	// Optional statistics must not prevent playback on older libmpv builds.
	// The worker receives changes alongside the existing playback events.
	if !s.audioOnly {
		if !source.vod {
			// With mpv's default timestamp rebasing, time-pos is relative
			// to this source PTS. Read it on the playback worker only.
			s.observe(s.h, mpvDemuxStart, "demuxer-start-time", mpvDouble)
		}
		s.observe(s.h, mpvHWDec, "hwdec-current", mpvString)
		s.observe(s.h, mpvCodec, "current-tracks/video/codec", mpvString)
		s.observe(s.h, mpvBuffered, "demuxer-cache-duration", mpvDouble)
		s.observe(s.h, mpvVODrops, "frame-drop-count", mpvInt)
		s.observe(s.h, mpvDecoderDrops, "decoder-frame-drop-count", mpvInt)
	}
	if s.p.isClosed() {
		return context.Canceled
	}
	if err := s.send(s.h, 1, "loadfile", path, "replace"); err != nil {
		return err
	}
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-s.p.wake:
		case <-timer.C:
		}
		s.p.mu.Lock()
		want, closed := s.p.want, s.p.closed
		s.p.mu.Unlock()
		if closed {
			return context.Canceled
		}
		if want != s.controls {
			s.apply(want)
		}
		previousDecoder := s.state.decoder
		for {
			ev := s.event(s.h, 0)
			if ev == nil || ev.id == 0 {
				break
			}
			if err := s.handle(ev); err != nil {
				return err
			}
		}
		var frame *image.RGBA
		if s.render != 0 && s.needsFrame() {
			var err error
			frame, err = s.draw()
			if err != nil {
				return err
			}
			if frame != nil {
				s.state.pictures++
			}
		}
		ready := s.loaded && s.restarted && (s.audioOnly || s.state.pictures > 0)
		initial := ready && !s.state.ready
		s.state.ready = s.state.ready || ready
		s.p.mu.Lock()
		if s.p.closed {
			s.p.mu.Unlock()
			return context.Canceled
		}
		s.p.status = s.state
		if s.p.want.seekID != s.controls.seekID {
			s.p.status.ended = false
		}
		if frame != nil {
			s.buffer, s.p.next = s.p.next, frame
			if s.buffer == nil {
				s.buffer, s.p.spare = s.p.spare, nil
			}
		}
		s.p.mu.Unlock()
		s.reportStats(initial, previousDecoder)
		if initial {
			opened <- nil
		}
		delay := 8 * time.Millisecond
		if s.state.ready && (want.paused || s.state.ended) {
			delay = 80 * time.Millisecond
		} else if s.audioOnly {
			delay = 25 * time.Millisecond
		}
		timer.Reset(delay)
	}
}

func (s *mpvSession) needsFrame() bool {
	if s.renderUpdate(s.render)&1 != 0 {
		return true
	}
	// A slow first decode can miss the VO deadline. libmpv then retains
	// the dropped frame for redraw but clears UPDATE_FRAME. We open paused,
	// so no subsequent frame will wake us until after open has succeeded.
	if s.state.pictures == 0 && s.loaded && s.restarted && s.state.voDrops > 0 &&
		s.state.width > 0 && s.state.height > 0 {
		mpvDiagf("session=%d redraw_first_frame drops=%d", s.p.life.id, s.state.voDrops)
		return true
	}
	return false
}

func (s *mpvSession) handle(ev *mpvEvent) error {
	switch ev.id {
	case 1:
		return errors.New("libmpv: unexpected shutdown")
	case 5: // command reply
		if ev.tag == 1 && ev.code < 0 {
			return fmt.Errorf("libmpv: load failed (%d)", ev.code)
		}
		if ev.tag == mpvBoostCommand && ev.code < 0 && s.boostBase > 0 && s.boostBase != s.controls.volume {
			// During a track switch the old filter can disappear before the
			// command arrives. Seed the replacement with the latest gain.
			s.installBoost(s.controls.volume)
		}
	case 7: // end file
		if ev.data == nil {
			return errors.New("libmpv: missing end event")
		}
		end := (*struct{ reason, code int32 })(ev.data)
		if end.reason == 5 {
			break
		}
		if end.reason == 4 || !s.state.ready {
			return fmt.Errorf("libmpv: playback failed (%d)", end.code)
		}
		s.state.ended = true
	case 8:
		s.loaded = true
	case 17:
		s.dimensions()
	case 18: // audio reconfiguration resets lavfi's runtime parameters
		if s.boostBase > 0 && s.boostBase != s.controls.volume {
			s.updateBoost(s.controls.volume)
		}
	case 21:
		s.restarted = true
	case 22:
		prop := (*mpvProperty)(ev.data)
		switch ev.tag {
		case mpvHWDec:
			s.state.decoder = mpvPropertyString(prop)
			return nil
		case mpvCodec:
			s.state.codec = mpvPropertyString(prop)
			return nil
		case mpvDemuxStart:
			s.state.demuxStart, s.state.demuxStartKnown = 0, false
			if prop != nil && prop.format == mpvDouble && prop.data != nil {
				v := *(*float64)(prop.data)
				// Zero and negative timestamps are valid demux origins.
				if math.Abs(v) < float64(math.MaxInt64)/float64(time.Second) {
					s.state.demuxStart, s.state.demuxStartKnown = time.Duration(math.Round(v*float64(time.Second))), true
				}
			}
			return nil
		case mpvBuffered:
			s.state.buffered, s.state.bufferKnown = 0, false
			if prop != nil && prop.format == mpvDouble && prop.data != nil {
				v := *(*float64)(prop.data)
				if v >= 0 && v < float64(math.MaxInt64)/float64(time.Second) {
					s.state.buffered, s.state.bufferKnown = time.Duration(v*float64(time.Second)), true
				}
			}
			return nil
		case mpvVODrops:
			s.state.voDrops, s.state.voKnown = mpvDropCount(prop)
			return nil
		case mpvDecoderDrops:
			s.state.decoderDrops, s.state.decoderKnown = mpvDropCount(prop)
			return nil
		}
		if prop == nil || prop.data == nil {
			break
		}
		switch prop.format {
		case mpvDouble:
			value := *(*float64)(prop.data)
			if value >= 0 && value < float64(math.MaxInt64)/float64(time.Second) {
				d := time.Duration(value * float64(time.Second))
				switch ev.tag {
				case mpvPosition:
					s.state.pos = d
				case mpvDuration:
					s.state.duration = d
				}
			}
		case mpvFlag:
			v := *(*int32)(prop.data) != 0
			switch ev.tag {
			case mpvEOF:
				s.state.ended = v
			case mpvCaching:
				s.state.buffering = v
			}
		}
	}
	return nil
}

// mpv owns the char** until mpv_wait_event returns again. Only keep plain
// codec/backend identifiers in snapshots and diagnostics.
func mpvPropertyString(prop *mpvProperty) string {
	if prop == nil || prop.format != mpvString || prop.data == nil {
		return ""
	}
	ptr := *(**byte)(prop.data)
	if ptr == nil {
		return ""
	}
	v := windows.BytePtrToString(ptr)
	if len(v) > 48 {
		return ""
	}
	for _, ch := range v {
		if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '-' || ch == '_') {
			return ""
		}
	}
	return v
}

func (s *mpvSession) reportStats(initial bool, previousDecoder string) {
	if s.audioOnly {
		return
	}
	now := time.Now()
	event := "sample"
	switch {
	case !s.state.ready:
		if now.Sub(s.p.life.started) < 5*time.Second || now.Before(s.nextReport) {
			return
		}
		event = fmt.Sprintf("opening loaded=%t restarted=%t", s.loaded, s.restarted)
	case initial:
		event = "first_frame"
	case s.state.decoder != previousDecoder:
		event = "decoder_change"
	case now.Before(s.nextReport):
		return
	}
	s.nextReport = now.Add(30 * time.Second)
	s.logStats(event, now.Sub(s.p.life.started))
}

func (s *mpvSession) logStats(event string, elapsed time.Duration) {
	d := s.state
	mpvDiagf("session=%d %s elapsed_ms=%d codec=%s hwdec=%s size=%dx%d cache_known=%t cache_ms=%d buffering=%t drops_known=%t drops=%d frames=%d",
		s.p.life.id, event, elapsed.Milliseconds(), d.codec, d.decoder, d.width, d.height,
		d.bufferKnown, d.buffered.Milliseconds(), d.buffering, d.voKnown || d.decoderKnown, d.voDrops+d.decoderDrops, d.pictures)
}

func mpvDropCount(prop *mpvProperty) (int64, bool) {
	if prop != nil && prop.format == mpvInt && prop.data != nil {
		if n := *(*int64)(prop.data); n >= 0 {
			return n, true
		}
	}
	return 0, false
}

func (s *mpvSession) dimensions() {
	var w, h int64
	if s.get(s.h, "dwidth", mpvInt, unsafe.Pointer(&w)) >= 0 && s.get(s.h, "dheight", mpvInt, unsafe.Pointer(&h)) >= 0 && w > 0 && h > 0 && w <= 32768 && h <= 32768 {
		s.state.width, s.state.height = int(w), int(h)
	}
}

func (s *mpvSession) draw() (*image.RGBA, error) {
	if s.state.width == 0 {
		s.dimensions()
	}
	w, h := s.state.width, s.state.height
	if w == 0 || h == 0 {
		// An initial redraw notification can arrive before video reconfig.
		skip := int32(1)
		params := [...]mpvParam{{mpvSkipRender, unsafe.Pointer(&skip)}, {}}
		s.renderFrame(s.render, &params[0])
		return nil, nil
	}
	// Bound CPU staging memory for oversized sources without changing aspect.
	if scale := math.Sqrt(float64(w*h) / (4096 * 2160)); scale > 1 {
		w, h = max(1, int(float64(w)/scale)), max(1, int(float64(h)/scale))
	}
	bounds := image.Rect(0, 0, w, h)
	if s.buffer == nil || s.buffer.Rect != bounds {
		s.buffer = image.NewRGBA(bounds)
	}
	frame := s.buffer
	size := [2]int32{int32(w), int32(h)}
	format := [5]byte{'r', 'g', 'b', '0', 0}
	stride := uintptr(frame.Stride)
	params := [...]mpvParam{
		{mpvSWSize, unsafe.Pointer(&size[0])}, {mpvSWFormat, unsafe.Pointer(&format[0])},
		{mpvSWStride, unsafe.Pointer(&stride)}, {mpvSWPointer, unsafe.Pointer(&frame.Pix[0])}, {},
	}
	if code := s.renderFrame(s.render, &params[0]); code < 0 {
		return nil, fmt.Errorf("libmpv: render (%d)", code)
	}
	// rgb0 has an unspecified fourth byte. MyGo needs opaque RGBA.
	for i := 3; i < len(frame.Pix); i += 4 {
		frame.Pix[i] = 255
	}
	return frame, nil
}

const mpvBoostCommand = 3

// libmpv owns the audio samples. Keep its output volume at or below unity
// and boost before a look-ahead limiter. Change only the filter parameter
// while dragging the slider, so each step doesn't rebuild the audio chain.
func (s *mpvSession) updateBoost(volume float64) {
	volume = clamp(volume, 1, MaxVolumeBoost)
	if s.boostBase > 0 {
		gain := strconv.FormatFloat(volume, 'f', -1, 64)
		if s.send(s.h, mpvBoostCommand, "af-command", "puffinboost", "level_in", gain, "alimiter") == nil {
			return
		}
	}
	s.installBoost(volume)
}

func (s *mpvSession) installBoost(volume float64) {
	filter := ""
	if volume > 1 {
		filter = fmt.Sprintf("@puffinboost:lavfi=[alimiter=level_in=%g:limit=%g:level=false:latency=true]", volume, loudnessLimiterMax)
	}
	if s.set(s.h, "af", filter) < 0 {
		// Never fall back to unlimited amplification.
		s.set(s.h, "af", "")
		volume = 0
	}
	s.boostBase = volume
}

func (s *mpvSession) apply(c mpvControls) {
	old := s.controls
	number := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	set := func(name, value string) { s.set(s.h, name, value) }
	flag := func(name string, value bool) {
		if value {
			set(name, "yes")
		} else {
			set(name, "no")
		}
	}
	if c.paused && !old.paused {
		flag("pause", true)
	}
	if old.volume != c.volume {
		if c.volume > 1 {
			s.updateBoost(c.volume)
		} else if s.boostBase > 0 {
			s.installBoost(0)
		}
		set("volume", number(min(c.volume, 1)*100))
	}
	if old.speed != c.speed {
		set("speed", number(c.speed))
	}
	if old.muted != c.muted {
		flag("mute", c.muted)
	}
	if old.loop != c.loop || old.start != c.start || old.end != c.end {
		if c.loop {
			set("loop-file", "inf")
		} else {
			set("loop-file", "no")
		}
		if c.loop && c.end > c.start {
			set("ab-loop-a", number(c.start.Seconds()))
			set("ab-loop-b", number(c.end.Seconds()))
			set("ab-loop-count", "inf")
		} else if old.end > old.start {
			set("ab-loop-a", "no")
			set("ab-loop-b", "no")
		}
	}
	if old.seekID != c.seekID {
		s.state.ended = false
		mpvDiagf("session=%d seek sequence=%d", s.p.life.id, c.seekID)
		_ = s.send(s.h, 2, "seek", number(c.seek.Seconds()), "absolute+exact")
	}
	// With keep-open, libmpv pauses itself at EOF. A seek to replay
	// must resume it even if the app's desired state did not change.
	if !c.paused && (old.paused || old.seekID != c.seekID) {
		flag("pause", false)
	}
	s.controls = c
}
