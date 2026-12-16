package pandalive

import (
	"bufio"
	"cmp"
	"context"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"douyin/internal/live"
)

type variant struct {
	quality live.Quality
	height  int
	url     string
}

var (
	resolution = regexp.MustCompile(`(?:^|,)RESOLUTION=([0-9]+)x([0-9]+)(?:,|$)`)
	bandwidth  = regexp.MustCompile(`(?:^|,)BANDWIDTH=([0-9]+)(?:,|$)`)
)

// IVS playlists contain muxed AVC/AAC streams. A master with separate audio
// needs the player to handle track selection, so leave it intact.
func variants(r io.Reader, base *url.URL) []variant {
	var out []variant
	sc := bufio.NewScanner(io.LimitReader(r, 512<<10))
	if !sc.Scan() || strings.TrimSpace(sc.Text()) != "#EXTM3U" {
		return nil
	}
	var attrs string
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if info, ok := strings.CutPrefix(line, "#EXT-X-STREAM-INF:"); ok {
			if strings.Contains(info, `AUDIO="`) {
				return nil
			}
			attrs = info
			continue
		}
		if line == "" || strings.HasPrefix(line, "#") || attrs == "" {
			continue
		}
		info := attrs
		attrs = ""
		dims := resolution.FindStringSubmatch(info)
		u, err := base.Parse(line)
		if err != nil || mediaURL(u.String()) == "" || dims == nil {
			continue
		}
		w, _ := strconv.Atoi(dims[1])
		h, _ := strconv.Atoi(dims[2])
		size := min(w, h)
		if size <= 0 || size > 16384 {
			continue
		}
		id := strconv.Itoa(size)
		q := live.Quality{ID: id, Label: id + "p"}
		if m := bandwidth.FindStringSubmatch(info); m != nil {
			q.Bitrate, _ = strconv.Atoi(m[1])
		}
		out = append(out, variant{q, size, u.String()})
	}
	if sc.Err() != nil {
		return nil
	}
	slices.SortFunc(out, func(a, b variant) int {
		return cmp.Or(cmp.Compare(b.height, a.height), cmp.Compare(b.quality.Bitrate, a.quality.Bitrate))
	})
	return slices.CompactFunc(out, func(a, b variant) bool { return a.height == b.height })
}

// Pin a rendition for native players which may stall switching IVS streams.
// If this optional probe fails, keep the original adaptive URL. The guest
// client's transport uses the same proxy as the API, with no account cookies.
func (p *Provider) selectQuality(ctx context.Context, req live.StreamRequest, plan *live.StreamPlan) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, plan.HlsURL, nil)
	if err != nil {
		return
	}
	for k, v := range plan.Headers {
		r.Header.Set(k, v)
	}
	resp, err := p.guest.client.Do(r)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return
	}
	base := r.URL
	if resp.Request != nil && resp.Request.URL != nil {
		base = resp.Request.URL
	}
	vs := variants(resp.Body, base)
	if len(vs) == 0 {
		return
	}
	chosen := 0
	for i, v := range vs {
		if v.quality.ID == req.QualityID {
			chosen = i
		}
		plan.Qualities = append(plan.Qualities, v.quality)
	}
	auto := req.QualityID == "auto"
	plan.Qualities = append(plan.Qualities, live.Quality{ID: "auto", Label: "自动", Active: auto})
	if auto {
		return
	}
	plan.Qualities[chosen].Active = true
	plan.HlsURL = vs[chosen].url
}
