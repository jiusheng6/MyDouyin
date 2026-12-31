package live

import (
	"net/url"
	"slices"
	"strconv"
	"strings"
)

type hlsVariant struct {
	ID        string
	Label     string
	Bandwidth int
	Height    int
	URL       string
}

func parseHLSAttrs(raw string) map[string]string {
	out := make(map[string]string)
	for raw != "" {
		key, rest, ok := strings.Cut(raw, "=")
		if !ok {
			break
		}
		var value string
		if strings.HasPrefix(rest, `"`) {
			end := strings.IndexByte(rest[1:], '"')
			if end < 0 {
				break
			}
			value, rest = rest[1:1+end], rest[2+end:]
		} else if i := strings.IndexByte(rest, ','); i >= 0 {
			value, rest = rest[:i], rest[i:]
		} else {
			value, rest = rest, ""
		}
		out[strings.TrimSpace(key)] = value
		raw = strings.TrimPrefix(rest, ",")
	}
	return out
}

func parseHLSMaster(body string, base *url.URL) []hlsVariant {
	labels := make(map[string]string)
	var out []hlsVariant
	var pending *hlsVariant
	for line := range strings.SplitSeq(body, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "#EXT-X-MEDIA:"):
			attrs := parseHLSAttrs(strings.TrimPrefix(line, "#EXT-X-MEDIA:"))
			if attrs["TYPE"] == "VIDEO" {
				labels[attrs["GROUP-ID"]] = attrs["NAME"]
			}
		case strings.HasPrefix(line, "#EXT-X-STREAM-INF:"):
			attrs := parseHLSAttrs(strings.TrimPrefix(line, "#EXT-X-STREAM-INF:"))
			v := hlsVariant{ID: attrs["VIDEO"], Label: attrs["NAME"]}
			v.Bandwidth, _ = strconv.Atoi(attrs["BANDWIDTH"])
			if _, height, ok := strings.Cut(attrs["RESOLUTION"], "x"); ok {
				v.Height, _ = strconv.Atoi(height)
			}
			if v.Label == "" {
				v.Label = labels[v.ID]
			}
			pending = &v
		case line != "" && !strings.HasPrefix(line, "#") && pending != nil:
			v := *pending
			pending = nil
			if v.ID == "" || v.Height == 0 {
				continue
			}
			u, err := url.Parse(line)
			if err != nil {
				continue
			}
			if !u.IsAbs() {
				u = base.ResolveReference(u)
			}
			v.URL = u.String()
			if v.Label == "" {
				v.Label = v.ID
			}
			out = append(out, v)
		}
	}
	slices.SortStableFunc(out, func(a, b hlsVariant) int { return b.Bandwidth - a.Bandwidth })
	return out
}

// PickHLSVariant reads an Amazon IVS master playlist (Kick) and returns
// the variant req asks for, with every quality, best first. The URL is "" when
// body lists no variants.
func PickHLSVariant(body string, base *url.URL, req StreamRequest) (string, []Quality) {
	variants := parseHLSMaster(body, base)
	if len(variants) == 0 {
		return "", nil
	}
	selected := 0
	for i, v := range variants {
		if req.QualityID != "" && (v.ID == req.QualityID || v.Label == req.QualityID) {
			selected = i
			break
		}
	}
	if req.QualityID == "" && !req.AutoHighest {
		for i, v := range variants {
			if v.Height <= 720 {
				selected = i
				break
			}
		}
	}
	qualities := make([]Quality, 0, len(variants))
	for i, v := range variants {
		qualities = append(qualities, Quality{ID: v.ID, Label: v.Label, Bitrate: v.Bandwidth / 1000, Active: i == selected})
	}
	return variants[selected].URL, qualities
}
