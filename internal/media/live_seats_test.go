package media

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func seatsSEI(t *testing.T, app, rest string) []byte {
	t.Helper()
	quoted, err := json.Marshal(app)
	if err != nil {
		t.Fatal(err)
	}
	return levelSEI("avc", fmt.Sprintf(`{"app_data":%s%s}`, quoted, rest))
}

// #1973: the layouts as rooms on air told them on 2027-01-01, drawn over their
// pictures to check: a PK mixed by the server, and the same as the anchor's
// phone sends it, on the 1080×780 it crops of its picture.
func TestLiveSeats(t *testing.T) {
	flv, err := os.ReadFile(filepath.Join("..", "..", "testdata", "flv", "avc_aac.flv"))
	if err != nil {
		t.Fatal(err)
	}
	d, err := openFLVReader(bytes.NewReader(flv))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := firstKeyframe(t.Context(), d, io.NopCloser(nil), "FLV"); err != nil {
		t.Fatal(err)
	}
	video, _ := d.tracks()
	info, err := parseAVCSPS(video.SPS[0])
	if err != nil {
		t.Fatal(err)
	}
	canvas := fmt.Sprintf(`"canvas":{"width":%d,"height":%d}`, info.width, info.height)

	heard := func(sei []byte) []LiveSeat {
		p := &flvPlan{ctx: context.Background(), live: true, grew: make(chan struct{})}
		p.follow(nopCutter{}, liveTracks{video, nil}, []flvFrame{{video: true, data: sei}}, io.NopCloser(bytes.NewReader(nil)), true)
		localProxy.mu.Lock()
		localProxy.routes["seats-test"] = &proxyRoute{flv: p}
		localProxy.mu.Unlock()
		defer func() {
			localProxy.mu.Lock()
			delete(localProxy.routes, "seats-test")
			localProxy.mu.Unlock()
		}()
		seats := LiveSeats("http://127.0.0.1:1/s/seats-test/stream.m3u8")
		p.seatsUntil = time.Now().Add(-time.Second)
		if left := LiveSeats("http://127.0.0.1:1/s/seats-test/stream.m3u8"); left != nil {
			t.Errorf("a layout no longer told is still given: %+v", left)
		}
		return seats
	}
	for _, c := range []struct {
		name string
		sei  []byte
		want []LiveSeat
	}{
		{"mixed", seatsSEI(t, `{`+canvas+`,"grids":[{"uid_str":"1_b","x":0.5,"y":0.19,"w":0.5,"h":0.4062}],"mix_grids":[{"uid_str":"1_a","x":0,"y":0.19,"w":0.5,"h":0.4062},{"uid_str":"1_b","x":0.5,"y":0.19,"w":0.5,"h":0.4062}]}`, ""),
			[]LiveSeat{{"1_a", 0, 0.19, 0.5, 0.4062}, {"1_b", 0.5, 0.19, 0.5, 0.4062}}},
		{"cropped by the phone", seatsSEI(t, `{"canvas":{"width":1080,"height":780},"grids":[{"uid_str":"1_b","x":0.5,"y":0,"w":0.5,"h":1}]}`, `,"live_crop":{"crop_x":0,"crop_y":360,"crop_w":1080,"crop_h":780,"stride_w":1080,"stride_h":1920}`),
			[]LiveSeat{{"1_b", 0.5, 0.1875, 0.5, 0.40625}}},
		{"on another shape", seatsSEI(t, `{"canvas":{"width":100,"height":780},"grids":[{"uid_str":"1_b","x":0.5,"y":0,"w":0.5,"h":1}]}`, ""), nil},
		{"alone", seatsSEI(t, `{`+canvas+`,"grids":[]}`, ""), nil},
		{"loudness only", levelSEI("avc", `{"loudness":{"windowLoudness":-20}}`), nil},
	} {
		got := heard(c.sei)
		ok := len(got) == len(c.want)
		for i := 0; ok && i < len(got); i++ {
			g, w := got[i], c.want[i]
			ok = g.ID == w.ID && math.Abs(g.X-w.X)+math.Abs(g.Y-w.Y)+math.Abs(g.W-w.W)+math.Abs(g.H-w.H) < 1e-6
		}
		if !ok {
			t.Errorf("%s: seats %+v, want %+v", c.name, got, c.want)
		}
	}
}
