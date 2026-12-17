package app

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

// dyDMView describes the picture, not the whole player. Capture geometry at
// layout time so repaint-only frames never need to query the decoder.
type dyDMView struct {
	active                  bool
	ratio, zoom, panX, panY float32
}

func (a *app) dyDanmakuView(s *slot, pip bool) dyDMView {
	if s == nil {
		return dyDMView{}
	}
	s.dm.dyVideo = a.mode == modeDouyin && s.v.Live == nil && !s.v.IsAlbum()
	if !s.dm.dyVideo {
		return dyDMView{}
	}
	view := dyDMView{active: true, zoom: 1}
	w, h := s.v.W, s.v.H
	if s.vp != nil {
		if vw, vh := s.vp.Size(); vw > 0 && vh > 0 {
			w, h = vw, vh
		}
	}
	if w <= 0 || h <= 0 {
		return view
	}
	if !pip {
		turns := a.videoRotation.of(s.vp).turns
		w, h = rotatedVideoSize(w, h, turns)
		st := a.dyZoom()
		if crop := st.crop; crop != nil && !crop.active.Empty() && !crop.frame.Empty() && crop.active != crop.frame {
			cw, ch := rotatedVideoSize(crop.active.Dx(), crop.active.Dy(), turns)
			fw, fh := rotatedVideoSize(crop.frame.Dx(), crop.frame.Dy(), turns)
			view.ratio = (float32(w) / float32(h)) * (float32(cw) / float32(fw)) / (float32(ch) / float32(fh))
			return view
		}
		if a.dyScale.fit() != ui.Contain {
			return view
		}
		view.zoom, view.panX, view.panY = a.effectiveVideoZoom(), st.panX, st.panY
	}
	view.ratio = float32(w) / float32(h)
	return view
}

func (v dyDMView) picture(r ui.Rect) ui.Rect {
	if v.ratio <= 0 || r.W <= 0 || r.H <= 0 {
		return r
	}
	h := min(r.H, r.W/v.ratio) * v.zoom
	w := h * v.ratio
	x, y := (r.W-w)*0.5+v.panX, (r.H-h)*0.5+v.panY
	left, top := max(0, x), max(0, y)
	return ui.Rect{X: r.X + left, Y: r.Y + top, W: max(0, min(r.W, x+w)-left), H: max(0, min(r.H, y+h)-top)}
}

// A tall clip should not gain a dozen extra lanes when maximized. Area
// remains an upper bound and a density control, including on small PiPs.
func dyDMLanes(st danmakuStyle, w, h float32) (count, step int) {
	step = max(int(math.Round(float64(st.Size)))+14, int(math.Ceil(1.5*float64(st.Size)))+8)
	// At 50% use two lanes for wide videos, one for portrait. Dragging
	// above the default opens up additional lanes without changing shared
	// preferences for Bilibili, Hongguo and other video surfaces.
	target := 2
	if w < h {
		target = 1
	}
	count = max(1, int(math.Round(float64(st.Area/dmAreaDefault)*float64(target))))
	if st.Area > dmAreaDefault {
		count = target + int(math.Ceil(12*float64(st.Area-dmAreaDefault)))
	}
	if h > 0 {
		count = min(count, max(1, int(h*st.Area-dmTop)/step))
	}
	return count, step
}

// Budget two launches per lane per crossing. Use video time, including
// playback-rate compensation, so fast playback cannot flood the screen.
func (f *dmField) dyCrowded(at, duration time.Duration, lanes int) bool {
	separation := duration / time.Duration(2*lanes)
	for _, t := range f.tail[:lanes] {
		if t.used && at-t.at < separation {
			return true
		}
	}
	return false
}
