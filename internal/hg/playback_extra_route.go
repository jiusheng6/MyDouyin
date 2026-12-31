package hg

import (
	"bytes"
	"context"
	"log"

	"douyin/internal/hg/hgsign"
)

const (
	// defaultVideoTabSinglePath is the single-model GET endpoint
	// ($GET /reading/bookapi/video_tab/video_model/v:version/) from the official
	// client. It is an extra local-only fallback and is intentionally not part
	// of PlaybackConfig.Routes (whose four defaults are R2-signed route names).
	defaultVideoTabSinglePath               = "/reading/bookapi/video_tab/video_model/v1/"
	routeVideoTabSingle       PlaybackRoute = "video_tab_single"
)

func playbackAttemptPath(cfg PlaybackConfig, route PlaybackRoute) string {
	if route == routeVideoTabSingle {
		return defaultVideoTabSinglePath
	}
	return cfg.PathFor(route)
}

// tryVideoTabSingleRoute runs the extra local video_tab/video_model GET after
// the configured routes (and codec negotiation, if any) failed to produce a
// decodable stream. It never mutates gateway-error attempt accounting.
func (c *Client) tryVideoTabSingleRoute(
	ctx context.Context,
	dev deviceIdentity,
	episodeID, ctKey string,
	idType int,
	cfg PlaybackConfig,
	prof hgsign.SignProfile,
	osPlayer bool,
) (Playback, bool) {
	if ctx.Err() != nil {
		return Playback{}, false
	}
	route := routeVideoTabSingle
	raw, _, err := c.doPlaybackRoute(ctx, dev, route, episodeID, ctKey, idType, cfg, prof, playbackRouteOpts{osPlayer: osPlayer})
	if err != nil || len(bytes.TrimSpace(raw)) == 0 {
		return Playback{}, false
	}
	pb, _, perr := parseFallbackPlaybackWithAPI(raw, ctKey, episodeID)
	if perr != nil || !HasDecodableStream(pb) {
		return Playback{}, false
	}
	log.Printf("hg: playback extra route video_tab_single ep=%s resolved streams=%d", episodeID, len(pb.Streams))
	return pb, true
}
