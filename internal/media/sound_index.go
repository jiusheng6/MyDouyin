package media

import (
	"bytes"
	"context"
	"errors"
	"slices"
)

// indexSound has the route of a lone sound in fragmented MP4, as the audio
// track of a DASH stream is, serve audio.ts from any of its subsegments, as a
// split DASH stream's sound (serveSplitAudio): sidx says where each begins.
// Media Foundation does not read sidx: it finds a position in the plain file by
// going through every fragment before it, a request each, and the sound is
// silent meanwhile (#2033).
func (r *proxyRoute) indexSound(ctx context.Context) error {
	if r.responseTransform != nil || !bytes.Contains(r.headData, []byte("sidx")) {
		return errors.New("media: no segment index in the sound's head")
	}
	ts, err := newDASHTrackState(DASHTrack{URLs: []string{r.currentSource()}})
	if err != nil {
		return err
	}
	ts.cacheData = slices.Clone(r.headData)
	p := &dashPlan{client: r.client, headers: r.headers, mode: dashModeMuxedFMP4, audio: ts, onBytes: r.noteBytes}
	if err := p.initTrack(ctx, ts, true); err != nil {
		return err
	}
	if err := tsAudioSupported(ts.meta); err != nil {
		return err
	}
	r.sound = p
	r.dropHeadRest()
	return nil
}
