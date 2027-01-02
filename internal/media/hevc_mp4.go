//go:build windows || (darwin && !ios) || (linux && !android && !mydouyin_web)

package media

import (
	"encoding/binary"
	"errors"
	"image"
	"io"
	"os"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/gen2brain/h265/hevc"
)

// hevcMP4 reads the clear, fast-start file already downloaded for Source
// Reader. Audio still runs through the regular split player. Hongguo's
// constant-rate tracks have one picture per sample, reordered by the decoder.
type hevcMP4 struct {
	file                  *os.File
	meta                  InitTrackMeta
	samples               []sampleLoc
	keys                  []int
	step                  time.Duration
	dec                   hevc.Decoder
	pending               []*hevc.Picture
	input, output, target int
	end                   int          // the sample decoding stops before, a keyframe or the last
	shown                 []int        // each sample's place in display order, nil if not known
	top                   uint8        // the highest temporal layer, which no other refers to
	drop                  bool         // leave out the pictures of top
	fast                  *atomic.Bool // stream sets drop from it: playing at 2x or over
	buf                   []byte
}

var errHEVCTrack = errors.New("media: unsupported HEVC MP4 track")

func openHEVCMP4(path string) (*hevcMP4, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	d := &hevcMP4{file: f, fast: new(atomic.Bool)}
	if err := d.index(); err != nil {
		f.Close()
		return nil, err
	}
	d.limit()
	if _, err := d.Seek(0); err != nil {
		f.Close()
		return nil, err
	}
	return d, nil
}

func (d *hevcMP4) limit() {
	d.dec.FrameSizeLimit(2048 * 1152)
	d.dec.Threads(4)
}

func (d *hevcMP4) index() error {
	stat, err := d.file.Stat()
	if err != nil {
		return err
	}
	total := uint64(stat.Size())
	// The preflight parser expects the prefix through the first moov header.
	prefix := make([]byte, min(total, 4096))
	if _, err := io.ReadFull(d.file, prefix); err != nil {
		return err
	}
	moov, head := mp4ProgressiveMoov(prefix, total, d.file, mp4SplitMaxHead)
	tracks, err := parseBoxes(moov.payload(head, 0), moov.payloadOffset())
	if err != nil {
		return err
	}
	for _, track := range tracks {
		if track.typ != fourCC("trak") {
			continue
		}
		mdia := mp4Child(head, track, fourCC("mdia"))
		hdlr := mp4Child(head, mdia, fourCC("hdlr")).payload(head, 0)
		if len(hdlr) < 12 || string(hdlr[8:12]) != "vide" {
			continue
		}
		mdhd := mp4Child(head, mdia, fourCC("mdhd")).payload(head, 0)
		stbl := mp4Child(head, mp4Child(head, mdia, fourCC("minf")), fourCC("stbl"))
		box := func(name string) []byte { return mp4Child(head, stbl, fourCC(name)).payload(head, 0) }
		if parseInitStsd(box("stsd"), &d.meta) != nil || d.meta.Codec != "hevc" {
			return errHEVCTrack
		}
		be := binary.BigEndian.Uint32
		stsz, stts := box("stsz"), box("stts")
		if len(stsz) < 12 || be(stsz[8:]) > 1<<20 || len(stts) != 16 || be(stts[4:]) != 1 || be(stts[8:]) != be(stsz[8:]) {
			return errHEVCTrack
		}
		if len(mdhd) < 16 || mdhd[0] != 0 || be(mdhd[12:]) == 0 {
			return errHEVCTrack
		}
		d.step = time.Second * time.Duration(be(stts[12:])) / time.Duration(be(mdhd[12:]))
		if d.step < time.Second/120 || d.step > time.Second {
			return errHEVCTrack
		}
		sizes, err := parseStsz(stsz)
		if err != nil {
			return err
		}
		chunks, err := parseStco(box("stco"))
		if err != nil {
			return err
		}
		mapping, err := parseStsc(box("stsc"))
		if err != nil {
			return err
		}
		d.samples, _ = buildProgressiveSamples(sizes, chunks, mapping)
		if len(d.samples) == 0 || len(d.samples) != len(sizes) {
			return errHEVCTrack
		}
		for _, s := range d.samples {
			if s.descIdx != 1 || s.size == 0 || s.size > 16<<20 || s.offset+s.size > total {
				return errHEVCTrack
			}
		}
		stss := box("stss")
		if len(stss) < 12 || uint64(be(stss[4:]))*4 != uint64(len(stss)-8) || be(stss[8:]) != 1 {
			return errHEVCTrack
		}
		for i := 8; i < len(stss); i += 4 {
			k := int(be(stss[i:])) - 1
			if k < 0 || k >= len(sizes) || len(d.keys) > 0 && k <= d.keys[len(d.keys)-1] {
				return errHEVCTrack
			}
			d.keys = append(d.keys, k)
		}
		d.shown = hevcShown(box("ctts"), len(sizes), int64(be(stts[12:])))
		if len(d.meta.SPS) > 0 && len(d.meta.SPS[0]) > 2 {
			d.top = d.meta.SPS[0][2] >> 1 & 7 // sps_max_sub_layers_minus1
		}
		return nil
	}
	return errHEVCTrack
}

// hevcShown is where each of n samples, step apart, comes in display order by
// their composition offsets, nil when that is not one sample in each place.
func hevcShown(ctts []byte, n int, step int64) []int {
	if len(ctts) < 8 || step <= 0 {
		return nil
	}
	at := make([]int64, 0, n)
	for e := ctts[8:]; len(e) >= 8; e = e[8:] {
		count, offset := binary.BigEndian.Uint32(e), int64(int32(binary.BigEndian.Uint32(e[4:])))
		if uint64(count) > uint64(n-len(at)) {
			return nil
		}
		for range count {
			at = append(at, int64(len(at))*step+offset)
		}
	}
	if len(at) != n || n == 0 {
		return nil
	}
	first := slices.Min(at)
	shown, taken := make([]int, n), make([]bool, n)
	for i, t := range at {
		k := (t - first) / step
		if (t-first)%step != 0 || k >= int64(n) || taken[k] {
			return nil
		}
		shown[i], taken[k] = int(k), true
	}
	return shown
}

func (d *hevcMP4) Seek(at time.Duration) (time.Duration, error) {
	d.target = int(min(max(0, at)/d.step, time.Duration(len(d.samples)-1)))
	key := 0
	for _, k := range d.keys {
		if k > d.target {
			break
		}
		key = k
	}
	if err := d.start(key); err != nil {
		return 0, err
	}
	return time.Duration(d.target) * d.step, nil
}

// start has the decoder begin at key, a keyframe.
func (d *hevcMP4) start(key int) error {
	d.input, d.output, d.end = key, key, len(d.samples)
	d.pending, d.drop = nil, false
	d.dec.Reset()
	for _, set := range [][][]byte{d.meta.VPS, d.meta.SPS, d.meta.PPS} {
		for _, raw := range set {
			if err := d.decode(raw); err != nil {
				return err
			}
		}
	}
	return nil
}

func (d *hevcMP4) decode(raw []byte) error {
	nal, ok := hevc.ParseNAL(raw)
	if !ok {
		return errHEVCTrack
	}
	if d.drop && nal.Type.IsVCL() && nal.TemporalID == d.top {
		return nil
	}
	nal.Tag = uint64(max(0, d.input-1))
	pics, err := d.dec.DecodeNAL(nal)
	d.pending = append(d.pending, pics...)
	return err
}

func (d *hevcMP4) readSample() error {
	if d.input == d.end {
		d.pending = d.dec.Flush()
		d.input++
		return nil
	}
	if d.input > d.end {
		return io.EOF
	}
	s := d.samples[d.input]
	d.input++
	if cap(d.buf) < int(s.size) {
		d.buf = make([]byte, s.size)
	}
	b := d.buf[:s.size]
	if _, err := d.file.ReadAt(b, int64(s.offset)); err != nil {
		return err
	}
	for len(b) > 0 {
		n := d.meta.NALLengthSize
		if len(b) < n {
			return errHEVCTrack
		}
		var size uint64
		for _, v := range b[:n] {
			size = size<<8 | uint64(v)
		}
		b = b[n:]
		if size == 0 || size > uint64(len(b)) {
			return errHEVCTrack
		}
		if err := d.decode(b[:size]); err != nil {
			return err
		}
		b = b[size:]
	}
	return nil
}

func (d *hevcMP4) Next() (ui.VideoFrame, error) {
	p, err := d.nextPicture()
	if err != nil {
		return ui.VideoFrame{}, err
	}
	defer p.Release()
	return ui.VideoFrame{Image: hevcRGBA(p), Duration: d.step}, nil
}

// The decoder runs on one core unless the stream has wavefronts, which
// Hongguo's has not: about 70 pictures a second of 1080p on a 2024 laptop, half
// that in busy scenes, where 2x needs 60. So hevcWorkers decoders each take
// every hevcWorkers-th run between IDR pictures, which refer to nothing outside
// it (#1992). Each queues up to hevcAhead 4:2:0 pictures, 3 MiB at 1080p, which
// are converted in display order. From 2x on, they leave out the top temporal
// layer, every other picture: as many a second still show as at 1x.
const hevcAhead = 24

var hevcWorkers = min(3, max(1, runtime.GOMAXPROCS(0)/2))

type hevcWorker struct {
	d        *hevcMP4
	pictures chan hevcOutput
	recycle  chan *hevc.Picture // back to d's pool, which only its goroutine touches
}

// hevcOutput is a picture and the place after its own in display order, or why
// the run has no more: io.EOF at its end.
type hevcOutput struct {
	*hevc.Picture
	next int
	err  error
}

func (d *hevcMP4) stream(stop <-chan struct{}, frames chan<- sourceFrame) {
	runs, shown := d.runs(), max(d.output, d.target)
	workers := make([]hevcWorker, min(hevcWorkers, len(runs)))
	var wg sync.WaitGroup
	defer wg.Wait()
	for i := range workers {
		w := hevcWorker{d, make(chan hevcOutput, hevcAhead), make(chan *hevc.Picture, hevcAhead+1)}
		if i > 0 {
			w.d = &hevcMP4{file: d.file, meta: d.meta, samples: d.samples, step: d.step, shown: d.shown, top: d.top, fast: d.fast}
			w.d.limit()
		}
		workers[i] = w
		wg.Go(func() {
			for r := i; r < len(runs); r += len(workers) {
				if !w.decode(runs[r], r > 0, stop) {
					return
				}
			}
		})
	}
	send := func(f sourceFrame) bool {
		select {
		case <-stop:
			return false
		case frames <- f:
			return true
		}
	}
	for r := range runs {
		w := workers[r%len(workers)]
		for {
			var p hevcOutput
			select {
			case <-stop:
				return
			case p = <-w.pictures:
			}
			if p.err == io.EOF {
				break
			}
			if p.err != nil {
				send(sourceFrame{err: p.err})
				return
			}
			// One also takes the time of those left out before it.
			f := ui.VideoFrame{Image: hevcRGBA(p.Picture), Duration: time.Duration(p.next-shown) * d.step}
			shown = p.next
			// Recycling is optional. Never wait for a decoder that has exited.
			select {
			case w.recycle <- p.Picture:
			default:
			}
			if !send(sourceFrame{VideoFrame: f}) {
				return
			}
		}
	}
	send(sourceFrame{err: io.EOF})
}

// decode queues the pictures of run, which the decoder is already in unless
// restart, and reports whether to go on to the next one.
func (w hevcWorker) decode(run [2]int, restart bool, stop <-chan struct{}) bool {
	var err error
	if restart {
		w.d.target = run[0]
		err = w.d.start(run[0])
	}
	w.d.end = run[1]
	for {
		select {
		case <-stop:
			return false
		default:
		}
		for len(w.recycle) > 0 {
			(<-w.recycle).Release()
		}
		var out hevcOutput
		if err == nil {
			w.d.drop = w.d.fast.Load() && w.d.shown != nil && w.d.top > 0
			out.Picture, err = w.d.nextPicture()
			out.next = w.d.output
		}
		out.err = err
		select {
		case <-stop:
			return false
		case w.pictures <- out:
		}
		if err != nil {
			return err == io.EOF
		}
	}
}

// runs are the samples left to decode, from the one the decoder is at, split
// before each IDR picture. The pictures after another kind of keyframe may
// refer to ones before it.
func (d *hevcMP4) runs() [][2]int {
	var runs [][2]int
	from := d.input
	for _, k := range d.keys {
		if k > from && d.idr(k) {
			runs = append(runs, [2]int{from, k})
			from = k
		}
	}
	return append(runs, [2]int{from, len(d.samples)})
}

// idr reports whether sample i begins with an IDR picture, past any
// parameter sets and SEI.
func (d *hevcMP4) idr(i int) bool {
	s, n := d.samples[i], uint64(d.meta.NALLengthSize)
	for at := uint64(0); at+n < s.size; {
		b := make([]byte, n+1)
		if _, err := d.file.ReadAt(b, int64(s.offset+at)); err != nil {
			return false
		}
		if t := hevc.NALType(b[n] >> 1 & 0x3f); t.IsVCL() {
			return t.IsIDR()
		}
		var size uint64
		for _, v := range b[:n] {
			size = size<<8 | uint64(v)
		}
		at += n + size
	}
	return false
}

func (d *hevcMP4) nextPicture() (*hevc.Picture, error) {
	for {
		for len(d.pending) == 0 {
			if err := d.readSample(); err != nil {
				return nil, err
			}
		}
		p := d.pending[0]
		d.pending = d.pending[1:]
		if d.shown != nil {
			d.output = d.shown[p.Tag]
		}
		d.output++
		if d.output <= d.target {
			p.Release()
			continue
		}
		if p.Corrupt || p.ChromaFormat != 1 || p.BitDepth != 8 || p.BitDepthC != 8 || p.FullRange {
			p.Release()
			return nil, errHEVCTrack
		}
		return p, nil
	}
}

// BT.709 studio range. image.YCbCr's conversion assumes full-range JPEG.
func hevcRGBA(p *hevc.Picture) *image.RGBA {
	return yuvPicture{y: p.Y, u: p.Cb, v: p.Cr, strideY: p.StrideY, strideC: p.StrideC, stepC: 1,
		x0: p.CropX, y0: p.CropY, w: p.CropW, h: p.CropH}.rgba(bt709)
}
