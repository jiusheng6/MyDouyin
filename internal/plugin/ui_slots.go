package plugin

import (
	"math"
	"strconv"
	"strings"
)

const (
	// MinCardAspect and MaxCardAspect bound plugin-declared cover aspect ratios
	// (width / height) so malformed values never collapse or blow up card grids.
	MinCardAspect = 0.45
	MaxCardAspect = 2.40
)

const (
	ChannelViewShelves     = "shelves"
	ChannelViewGrid        = "grid"
	ChannelViewMasonry     = "masonry"
	ChannelViewStream      = "stream"
	ChannelViewSplitReader = "split_reader"
	ChannelViewProfile     = "profile"
	ChannelViewShortFeed   = "short_feed"
)

type ChannelViewOptions struct {
	MinColWidth   int     `json:"minColWidth,omitempty"`
	MaxCols       int     `json:"maxCols,omitempty"`
	MinAspect     float64 `json:"minAspect,omitempty"`
	MaxAspect     float64 `json:"maxAspect,omitempty"`
	DefaultAspect float64 `json:"defaultAspect,omitempty"`
	CardAspect    string  `json:"cardAspect,omitempty"`
	CardStyle     string  `json:"cardStyle,omitempty"` // e.g. "social", "note", "poster", "reels"
}

type CardBadge struct {
	Text     string `json:"text,omitempty"`
	Icon     string `json:"icon,omitempty"`     // "images", "reels", "video", "live", "pin", or bundle svg path
	Position string `json:"position,omitempty"` // "top_left", "top_right", "bottom_right"
	Color    string `json:"color,omitempty"`    // optional "#RRGGBB"
}

type CardAuthorView struct {
	Handle       string   `json:"handle,omitempty"`
	RingColors   []string `json:"ring_colors,omitempty"`   // e.g. ["#FEDA75", "#D62976"] for gradient story ring
	VerifiedKind string   `json:"verified_kind,omitempty"` // "blue", "gold", "gov"
}

type CardAction struct {
	ID          string `json:"id"` // "like", "collect", "comment", "repost", "follow", or custom
	Label       string `json:"label,omitempty"`
	Icon        string `json:"icon,omitempty"`
	Count       int64  `json:"count,omitempty"`
	Active      bool   `json:"active,omitempty"`
	ActiveColor string `json:"active_color,omitempty"`
}

// EffectiveView returns the normalized view container for this channel,
// preferring an explicit ChannelSpec.View and otherwise deriving a default
// from Kind and Manifest.Layout.
func (c ChannelSpec) EffectiveView(m Manifest) string {
	if v := strings.ToLower(strings.TrimSpace(c.View)); v != "" {
		return v
	}
	kind := strings.ToLower(strings.TrimSpace(c.Kind))
	if kind == ChannelViewShortFeed {
		return ChannelViewShortFeed
	}
	switch strings.ToLower(strings.TrimSpace(m.Layout)) {
	case LayoutWaterfall:
		return ChannelViewMasonry
	case LayoutTimeline:
		return ChannelViewStream
	case LayoutFeed:
		return ChannelViewSplitReader
	}
	if kind != "" {
		return kind
	}
	return ChannelViewGrid
}

// EffectiveCardStyle returns the normalized card style declared in ViewOptions.
func (c ChannelSpec) EffectiveCardStyle() string {
	if c.ViewOptions == nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(c.ViewOptions.CardStyle))
}

// ClampCardAspect clamps a numeric width/height ratio into [MinCardAspect, MaxCardAspect].
func ClampCardAspect(raw float64) float64 {
	if math.IsNaN(raw) || math.IsInf(raw, 0) || raw <= 0 {
		return 0
	}
	return math.Min(MaxCardAspect, math.Max(MinCardAspect, raw))
}

// ParseAspectRatio parses a plugin-declared cover aspect ratio string (width/height):
// named presets ("portrait", "landscape", "square", "poster", "竖屏", "横屏"),
// W:H / W/H / WxH ratios (e.g. "4:3", "3:4", "16:9", "9:16", "1:1", "2:3"),
// or positive decimal numbers, clamped to [MinCardAspect, MaxCardAspect].
func ParseAspectRatio(raw string) (float64, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return 0, false
	}
	switch s {
	case "portrait", "vertical", "竖屏", "竖图", "竖版":
		return 3.0 / 4.0, true
	case "landscape", "horizontal", "横屏", "横图", "横版":
		return 16.0 / 9.0, true
	case "square", "正方形", "方图":
		return 1.0, true
	case "poster", "海报":
		return 0.7, true
	}
	for _, sep := range []string{":", "/", "x", "×"} {
		if parts := strings.Split(s, sep); len(parts) == 2 {
			w, errW := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
			h, errH := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
			if errW != nil || errH != nil || math.IsNaN(w) || math.IsNaN(h) || math.IsInf(w, 0) || math.IsInf(h, 0) || w <= 0 || h <= 0 {
				return 0, false
			}
			r := ClampCardAspect(w / h)
			return r, r > 0
		}
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false
	}
	r := ClampCardAspect(v)
	return r, r > 0
}

// EffectiveAspect resolves the card's own declared cover width/height ratio.
func (c CatalogCard) EffectiveAspect() (float64, bool) {
	for _, raw := range []string{c.CoverAspect, c.Aspect} {
		if r, ok := ParseAspectRatio(raw); ok {
			return r, true
		}
	}
	if r := ClampCardAspect(c.PosterAspect); r > 0 {
		return r, true
	}
	if c.Width > 0 && c.Height > 0 {
		r := ClampCardAspect(float64(c.Width) / float64(c.Height))
		return r, r > 0
	}
	return 0, false
}

// EffectiveAspect resolves a FeedSection's declared cover aspect ratio.
func (s FeedSection) EffectiveAspect() (float64, bool) {
	if r, ok := ParseAspectRatio(s.CardAspect); ok {
		return r, true
	}
	return ParseAspectRatio(s.Aspect)
}

// EffectiveAspect resolves a BrowsePage's declared cover aspect ratio.
func (b BrowsePage) EffectiveAspect() (float64, bool) {
	if r, ok := ParseAspectRatio(b.CardAspect); ok {
		return r, true
	}
	return ParseAspectRatio(b.Aspect)
}

// EffectiveCardAspect resolves the manifest-level default cover aspect ratio.
func (m Manifest) EffectiveCardAspect() (float64, bool) {
	return ParseAspectRatio(m.CardAspect)
}

// EffectiveCardAspect resolves the channel-level declared cover aspect ratio.
func (c ChannelSpec) EffectiveCardAspect() (float64, bool) {
	if r, ok := ParseAspectRatio(c.CardAspect); ok {
		return r, true
	}
	if c.ViewOptions != nil {
		if r, ok := ParseAspectRatio(c.ViewOptions.CardAspect); ok {
			return r, true
		}
		if r := ClampCardAspect(c.ViewOptions.DefaultAspect); r > 0 {
			return r, true
		}
	}
	return 0, false
}

// ResolveCardAspect resolves cover width/height ratio with precedence:
// card > scopeAspects (page/section, filter/category, channel) > manifest.
func ResolveCardAspect(card CatalogCard, manifest Manifest, scopeAspects ...string) (float64, bool) {
	if r, ok := card.EffectiveAspect(); ok {
		return r, true
	}
	for _, raw := range scopeAspects {
		if r, ok := ParseAspectRatio(raw); ok {
			return r, true
		}
	}
	return manifest.EffectiveCardAspect()
}

// ClampAspect clamps a card's raw aspect ratio (width/height) to the bounds
// declared in ViewOptions, falling back to sensible defaults for the cardStyle.
func (c ChannelSpec) ClampAspect(raw float64) float32 {
	minA, maxA, defA := 0.75, 4.0/3.0, 0.75
	switch c.EffectiveCardStyle() {
	case "reels":
		minA, maxA, defA = 0.56, 0.78, 0.5625
	case "social":
		minA, maxA, defA = 0.65, 1.33, 0.8
	case "poster":
		minA, maxA, defA = 0.65, 0.75, 0.7
	}
	explicitMin, explicitMax := false, false
	applyDefault := func(raw string) {
		if parsed, ok := ParseAspectRatio(raw); ok {
			defA = parsed
			if !explicitMin {
				minA = math.Min(minA, defA)
			}
			if !explicitMax {
				maxA = math.Max(maxA, defA)
			}
		}
	}
	if opts := c.ViewOptions; opts != nil {
		if opts.MinAspect > 0 {
			minA, explicitMin = opts.MinAspect, true
		}
		if opts.MaxAspect > 0 {
			maxA, explicitMax = opts.MaxAspect, true
		}
		if opts.DefaultAspect > 0 {
			defA = opts.DefaultAspect
		} else {
			applyDefault(opts.CardAspect)
		}
	}
	applyDefault(c.CardAspect)
	if minA > maxA {
		maxA = minA
	}
	if raw <= 0 {
		return float32(math.Min(maxA, math.Max(minA, defA)))
	}
	return float32(math.Min(maxA, math.Max(minA, raw)))
}

// ClampCardAspect resolves a card's aspect ratio for a masonry/social channel,
// honoring card > scope > channel > manifest precedence.
func (c ChannelSpec) ClampCardAspect(card CatalogCard, manifest Manifest, scopeAspects ...string) float32 {
	if strings.TrimSpace(card.CoverAspect) != "" || strings.TrimSpace(card.Aspect) != "" || (card.Width > 0 && card.Height > 0) {
		if r, ok := card.EffectiveAspect(); ok {
			return c.clampExplicitBounds(r)
		}
	}
	if card.PosterAspect > 0 {
		return c.ClampAspect(card.PosterAspect)
	}
	for _, raw := range scopeAspects {
		if r, ok := ParseAspectRatio(raw); ok {
			return c.clampExplicitBounds(r)
		}
	}
	if r, ok := c.EffectiveCardAspect(); ok {
		return c.ClampAspect(r)
	}
	if r, ok := manifest.EffectiveCardAspect(); ok {
		return c.clampExplicitBounds(r)
	}
	return c.ClampAspect(0)
}

func (c ChannelSpec) clampExplicitBounds(r float64) float32 {
	if opts := c.ViewOptions; opts != nil {
		if opts.MinAspect > 0 && r < opts.MinAspect {
			r = opts.MinAspect
		}
		if opts.MaxAspect > 0 && r > opts.MaxAspect {
			r = opts.MaxAspect
		}
	}
	return float32(ClampCardAspect(r))
}
