package plugin

import "strings"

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
	if opts := c.ViewOptions; opts != nil {
		if opts.MinAspect > 0 {
			minA = opts.MinAspect
		}
		if opts.MaxAspect > 0 {
			maxA = opts.MaxAspect
		}
		if opts.DefaultAspect > 0 {
			defA = opts.DefaultAspect
		}
	}
	if minA > maxA {
		maxA = minA
	}
	if raw <= 0 {
		if defA < minA {
			return float32(minA)
		}
		if defA > maxA {
			return float32(maxA)
		}
		return float32(defA)
	}
	if raw < minA {
		return float32(minA)
	}
	if raw > maxA {
		return float32(maxA)
	}
	return float32(raw)
}
