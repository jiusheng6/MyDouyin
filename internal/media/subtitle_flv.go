package media

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"slices"
	"sync/atomic"
	"time"
)

// libmpv consumes a single endless HTTP-FLV response. Keep a bounded window
// of compressed audio from the beginning, so enabling subtitles midstream
// needs neither another connection nor a second copy of the video. Only the
// subtitle reader performs muxing, disk I/O or decoding.
type flvAudioTap struct {
	ctx        context.Context
	connection atomic.Uint64
	track      atomic.Pointer[flvAudioTrack]
}

// One writer per track. Immutable packets let the proxy overwrite old slots
// without waiting for a subtitle reader, including a paused or slow decoder.
type flvAudioTrack struct {
	meta    *InitTrackMeta
	latest  atomic.Pointer[flvAudioPacket]
	packets [1024]atomic.Pointer[flvAudioPacket] // ~22s of 48 kHz AAC
}

type flvAudioPacket struct {
	index uint64
	at    time.Duration
	data  []byte
}

func (t *flvAudioTap) watch(body io.ReadCloser) io.ReadCloser {
	return &flvAudioReader{ReadCloser: body, tap: t, connection: t.connection.Add(1)}
}

type flvAudioReader struct {
	io.ReadCloser
	tap               *flvAudioTap
	connection        uint64
	track             *flvAudioTrack
	d                 flvReader
	header            [11]byte
	started, disabled bool
	used, skip        int
	audio             []byte
	lastTS            uint32
}

func (r *flvAudioReader) Read(buf []byte) (int, error) {
	n, err := r.ReadCloser.Read(buf)
	if n > 0 && !r.disabled && r.tap.connection.Load() == r.connection {
		r.feed(buf[:n])
	}
	return n, err
}

// HTTP reads can split any field. Skip script and video payloads in place,
// and never propagate a malformed or unsupported tag to the playback path.
func (r *flvAudioReader) feed(b []byte) {
	for len(b) > 0 {
		switch {
		case r.skip > 0:
			n := min(len(b), r.skip)
			r.skip -= n
			b = b[n:]
		case r.audio != nil:
			n := copy(r.audio[r.used:], b)
			r.used += n
			b = b[n:]
			if r.used == len(r.audio) {
				ts := uint32(r.header[7])<<24 | binary.BigEndian.Uint32(r.header[3:7])&0xffffff
				f, ok, err := r.d.audioTag(r.audio, int64(ts))
				if err != nil {
					r.disabled = true
					return
				}
				if ok && len(f.data) > 0 {
					r.publish(ts, f.data)
				}
				r.audio, r.used, r.skip = nil, 0, 4
			}
		default:
			n := copy(r.header[r.used:], b)
			b = b[n:]
			r.used += n
			if r.used < len(r.header) {
				return
			}
			r.used = 0
			h := r.header[:]
			if !r.started {
				size := binary.BigEndian.Uint32(h[5:])
				if !isFLVHeader(h) || size < 9 || size > 1<<16 {
					r.disabled = true
					return
				}
				r.started = true
				r.skip = int(size) + 4 - len(h) // includes PreviousTagSize0
				continue
			}
			size := int(binary.BigEndian.Uint32(h[:4]) & 0xffffff)
			if h[0] == flvTagAudio && size >= 2 && size <= 8192 {
				r.audio = make([]byte, size)
			} else {
				r.skip = size + 4
			}
		}
	}
}

func (r *flvAudioReader) publish(ts uint32, data []byte) {
	delta := int32(ts - r.lastTS) // also handles a 32-bit millisecond clock wrap
	r.lastTS = ts
	m := r.d.audio
	if r.track != nil && r.track.meta != m {
		prev := r.track.meta
		if prev.Codec != m.Codec || prev.SampleRateIndex != m.SampleRateIndex ||
			prev.ChannelConfig != m.ChannelConfig || prev.AudioObjectType != m.AudioObjectType {
			r.track = nil
		}
	}
	p := &flvAudioPacket{data: data}
	if r.track == nil || delta < -1000 || delta > fragClockJump {
		r.track = &flvAudioTrack{meta: m}
	} else {
		last := r.track.latest.Load()
		p.index, p.at = last.index+1, last.at+time.Duration(max(0, delta))*time.Millisecond
	}
	r.track.packets[p.index%uint64(len(r.track.packets))].Store(p)
	r.track.latest.Store(p)
	if p.index == 0 && r.tap.connection.Load() == r.connection {
		r.tap.track.Store(r.track)
	}
}

// A subtitle session has its own timeline. Frame times normally start at
// zero like libmpv time-pos. Re-anchor only after a reconnect, a timestamp
// reset, or when the reader has fallen outside the retained window.
type subtitleFLV struct {
	tap    *flvAudioTap
	track  *flvAudioTrack
	offset time.Duration
}

func (s *subtitleFLV) read(ctx context.Context, at, length time.Duration) (SubtitlePCM, error) {
	ticker := time.NewTicker(80 * time.Millisecond)
	defer ticker.Stop()
	timeout := time.NewTimer(length + 8*time.Second)
	defer timeout.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return SubtitlePCM{}, err
		}
		if err := s.tap.ctx.Err(); err != nil {
			return SubtitlePCM{}, err
		}
		if track := s.tap.track.Load(); track != nil {
			if packets := s.window(track, at, length); len(packets) > 0 {
				return s.decode(ctx, packets, at, length)
			}
		}
		select {
		case <-ctx.Done():
			return SubtitlePCM{}, ctx.Err()
		case <-s.tap.ctx.Done():
			return SubtitlePCM{}, context.Canceled
		case <-timeout.C:
			return SubtitlePCM{}, errors.New("未收到可解码的直播音轨，请切换线路或画质")
		case <-ticker.C:
		}
	}
}

func (s *subtitleFLV) window(track *flvAudioTrack, at, length time.Duration) []*flvAudioPacket {
	last := track.latest.Load()
	n := uint64(len(track.packets))
	oldest := max(n, last.index+1) - n
	first := track.packets[oldest%n].Load()
	if first.index != oldest {
		return nil // writer advanced between loads
	}
	reconnected := s.track != nil && s.track != track
	if reconnected || at+100*time.Millisecond < first.at+s.offset || s.track == nil && at > last.at+time.Second {
		// Include the newest complete chunk if the CDN already sent a burst.
		s.offset = at - max(first.at, last.at-length-100*time.Millisecond)
	}
	s.track = track
	if last.at+s.offset < at+length {
		return nil
	}
	var packets []*flvAudioPacket
	for i := last.index; ; i-- {
		p := track.packets[i%n].Load()
		if p.index != i {
			return nil // overwritten during the snapshot
		}
		if p.at+s.offset <= at+length+100*time.Millisecond {
			packets = append(packets, p)
		}
		if i == first.index || i == 0 || p.at+s.offset <= at-100*time.Millisecond {
			break
		}
	}
	slices.Reverse(packets)
	return packets
}

func (s *subtitleFLV) decode(ctx context.Context, packets []*flvAudioPacket, at, length time.Duration) (SubtitlePCM, error) {
	meta := s.track.meta
	cfg, err := flvAudioConfig(meta)
	if err != nil || cfg == nil || cfg.sampleRate == 0 {
		return SubtitlePCM{}, errSubtitleCodec
	}
	// Reuse the live muxer's AAC / MP3 frame clock, including jitter correction.
	d := &flvReader{audio: meta}
	cut := fragCutter{cur: &frag{}, rate: int64(cfg.sampleRate), spf: int64(cfg.samplesPerFrame), apos: -1}
	start := packets[0].at
	for _, p := range packets {
		cut.addAudio((p.at - start).Milliseconds(), p.data, d)
	}
	if len(cut.cur.a) == 0 {
		return SubtitlePCM{}, errSubtitleCodec
	}
	seg := subtitleSegment{start: at, dur: length}
	offset := start + s.offset - at
	// Media Foundation accepts MPEG audio frames directly, but not MP3
	// wrapped in the fragmented MP4 we use for AAC.
	if meta.Codec == "mp3" {
		var data []byte
		for _, sample := range cut.cur.a {
			data = append(data, sample.Data...)
		}
		return decodeSubtitleSegmentBounded(ctx, data, ".mp3", seg, offset)
	}
	data := subtitleAudioFile(buildAudioTrak(2, cfg), cfg.sampleRate, cut.cur.a)
	return decodeSubtitleSegmentBounded(ctx, data, ".mp4", seg, offset)
}
