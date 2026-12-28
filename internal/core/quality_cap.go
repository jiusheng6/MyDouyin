package core

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var qualityLines = regexp.MustCompile(`(?i)(\d{3,4})\s*p`)

// qualityHeight is the lines a quality's label or ID names: "1080P 高清"
// 1080, "720p60" 720, "4K" 2160; 0 when it names none (原画, 蓝光).
func qualityHeight(q Quality) int {
	for _, s := range []string{q.Label, q.ID} {
		if m := qualityLines.FindStringSubmatch(s); m != nil {
			n, _ := strconv.Atoi(m[1])
			return n
		}
		switch u := strings.ToUpper(s); {
		case strings.Contains(u, "8K"):
			return 4320
		case strings.Contains(u, "4K"):
			return 2160
		case strings.Contains(u, "2K"):
			return 1440
		}
	}
	return 0
}

// cappedQuality is the ID of the finest of qs within maxHeight lines, to
// play instead of the active one above it; "" when the active one is within
// it, maxHeight is 0, or the heights cannot be read. With none within it,
// the lowest goes.
func cappedQuality(qs []Quality, maxHeight int) string {
	if maxHeight <= 0 {
		return ""
	}
	active := -1
	for i, q := range qs {
		if q.Active {
			active = i
		}
	}
	if active < 0 {
		return ""
	}
	if h := qualityHeight(qs[active]); h == 0 || h <= maxHeight {
		return ""
	}
	best, bestH, low, lowH := "", 0, "", 0
	for _, q := range qs {
		h := qualityHeight(q)
		if h == 0 {
			continue
		}
		if h <= maxHeight && h > bestH {
			best, bestH = q.ID, h
		}
		if low == "" || h < lowH {
			low, lowH = q.ID, h
		}
	}
	if best != "" {
		return best
	}
	return low
}

// qualityNames are the lines the sites' quality names stand for, finest
// first; 原画 is the source itself, finer than any other.
var qualityNames = []struct {
	name  string
	lines int
}{{"原画", 4320}, {"蓝光", 1080}, {"超清", 720}, {"高清", 480}, {"标清", 360}, {"流畅", 360}}

// namedHeight is qualityHeight reading the names too. 原画 goes by its name
// even with lines in the label: "原画1080P60" is finer than "蓝光4M".
func namedHeight(q Quality) int {
	h := qualityHeight(q)
	for _, n := range qualityNames {
		if strings.Contains(q.Label, n.name) && (h == 0 || n.name == "原画") {
			return n.lines
		}
	}
	return h
}

// wantedQuality is the ID of the quality of qs labelled want, else of the
// finest no finer than it, else of the lowest; "" when that is playing, or
// want says nothing.
func wantedQuality(qs []Quality, want string) string {
	if want == "" {
		return ""
	}
	pick := slices.IndexFunc(qs, func(q Quality) bool { return q.Label == want || q.ID == want })
	if limit := namedHeight(Quality{Label: want}); pick < 0 && limit > 0 {
		pickH := 0
		for i, q := range qs {
			h := namedHeight(q)
			if h == 0 {
				continue
			}
			finer := h > pickH || h == pickH && q.Active
			if pick < 0 || pickH > limit && h < pickH || h <= limit && finer {
				pick, pickH = i, h
			}
		}
	}
	if pick < 0 || qs[pick].Active {
		return ""
	}
	return qs[pick].ID
}
