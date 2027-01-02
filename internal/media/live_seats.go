package media

import (
	"encoding/json"
	"math"
	"strings"
	"time"
)

// LiveSeat is where a live room's picture shows one of the people on mic, in
// parts of its width and height; ID is what Douyin's list of them goes by.
type LiveSeat struct {
	ID         string
	X, Y, W, H float64
}

// Whoever mixes a room's picture tells its layout in the pictures' SEI every
// second or few, and stops once there is nobody to mix in.
const (
	liveSeatsEvery = 500 * time.Millisecond
	liveSeatsLast  = 15 * time.Second
)

// hearSeats takes the layout f tells, if it does.
func (p *flvPlan) hearSeats(f flvFrame, d frameReader) {
	if !f.video || time.Since(p.seatsAt) < liveSeatsEvery {
		return
	}
	video, _ := d.tracks()
	seiJSON(f.data, video, func(body string) bool {
		seats, ok := seatsJSON(body, video)
		if !ok {
			return false
		}
		p.seatsAt = time.Now()
		p.mu.Lock()
		p.seats, p.seatsUntil = seats, p.seatsAt.Add(liveSeatsLast)
		p.mu.Unlock()
		return true
	})
}

// LiveSeats is who the live stream behind proxyURL shows now, and where; nil
// for one that does not tell.
func LiveSeats(proxyURL string) []LiveSeat {
	r := localProxy.routeOf(proxyURL)
	if r == nil || r.flv == nil {
		return nil
	}
	r.flv.mu.Lock()
	defer r.flv.mu.Unlock()
	if time.Now().After(r.flv.seatsUntil) {
		return nil
	}
	return r.flv.seats
}

// seatsJSON reads the layout in an SEI's JSON; ok is false where it has none.
// A mixed picture's own is mix_grids, grids then being the guests alone. One
// the anchor's phone sends unmixed is laid out on the live_crop of it.
func seatsJSON(s string, video *InitTrackMeta) (seats []LiveSeat, ok bool) {
	from, to := strings.IndexByte(s, '{'), strings.LastIndexByte(s, '}')
	if from < 0 || to < from || !strings.Contains(s, `"app_data"`) {
		return nil, false
	}
	var msg struct {
		App  string `json:"app_data"`
		Crop struct {
			X float64 `json:"crop_x"`
			Y float64 `json:"crop_y"`
			W float64 `json:"crop_w"`
			H float64 `json:"crop_h"`
			// The whole picture's size.
			AllW float64 `json:"stride_w"`
			AllH float64 `json:"stride_h"`
		} `json:"live_crop"`
	}
	type grid struct {
		ID         string `json:"uid_str"`
		X, Y, W, H float64
	}
	var app struct {
		Canvas struct{ Width, Height float64 }
		Grids  []grid
		Mixed  []grid `json:"mix_grids"`
	}
	if json.Unmarshal([]byte(s[from:to+1]), &msg) != nil || json.Unmarshal([]byte(msg.App), &app) != nil {
		return nil, false
	}
	grids := app.Mixed
	if len(grids) == 0 {
		grids = app.Grids
	}
	x, y, w, h := 0.0, 0.0, 1.0, 1.0
	if c := msg.Crop; len(app.Mixed) == 0 && c.AllW > 0 && c.AllH > 0 && c.W == app.Canvas.Width && c.H == app.Canvas.Height {
		x, y, w, h = c.X/c.AllW, c.Y/c.AllH, c.W/c.AllW, c.H/c.AllH
	} else if !sameShape(app.Canvas.Width, app.Canvas.Height, video) {
		return nil, true // laid out on something other than the picture
	}
	for _, g := range grids {
		seat := LiveSeat{ID: g.ID, X: x + g.X*w, Y: y + g.Y*h, W: g.W * w, H: g.H * h}
		if g.ID != "" && seat.W > 0 && seat.H > 0 && seat.X >= 0 && seat.Y >= 0 && seat.X+seat.W <= 1.01 && seat.Y+seat.H <= 1.01 {
			seats = append(seats, seat)
		}
	}
	return seats, true
}

// sameShape reports whether a w×h canvas is the shape of video's picture,
// whose sides the encoder rounds.
func sameShape(w, h float64, video *InitTrackMeta) bool {
	if video == nil || len(video.SPS) == 0 || w <= 0 || h <= 0 {
		return false
	}
	var vw, vh int
	switch video.Codec {
	case "avc":
		info, err := parseAVCSPS(video.SPS[0])
		if err != nil {
			return false
		}
		vw, vh = int(info.width), int(info.height)
	case "hevc":
		info, err := parseHEVCSPS(video.SPS[0])
		if err != nil {
			return false
		}
		vw, vh = int(info.width), int(info.height)
	}
	return vw > 0 && vh > 0 && math.Abs(w*float64(vh)/(h*float64(vw))-1) < 0.05
}
