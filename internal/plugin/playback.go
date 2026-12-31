package plugin

import (
	"cmp"
	"net"
	"net/url"
	"strings"
)

// What the desktop's player (internal/app) and the core's sessions
// (internal/core) decide the same way about a plugin's episodes and lines.

// StepPlayableEpisodeIndex is the first episode going by delta from the one at
// from, past those locked (#1830), or -1 for none.
func StepPlayableEpisodeIndex(eps []EpisodeItem, from, delta int) int {
	if delta == 0 {
		return -1
	}
	for i := from + delta; i >= 0 && i < len(eps); i += delta {
		if !eps[i].Locked {
			return i
		}
	}
	return -1
}

// EpisodeLabel is the episode's title, or its number where it has none: 第2集.
func EpisodeLabel(ep EpisodeItem, number int) string {
	if t := strings.TrimSpace(ep.Title); t != "" {
		return t
	}
	return EpisodeRef{Number: number}.Short()
}

// MatchesLine is whether l is the line a stream names by its provider and its
// label. Lines may share a provider, so the labels tell them apart where both
// are known.
func MatchesLine(l LineOption, providerID, label string) bool {
	if !strings.EqualFold(strings.TrimSpace(l.ProviderID), strings.TrimSpace(providerID)) {
		return false
	}
	own, label := strings.TrimSpace(l.Label), strings.TrimSpace(label)
	return own == "" || label == "" || strings.EqualFold(own, label)
}

// LineTicket is what ResolveLine takes for a line with ResolveRequired.
func LineTicket(l LineOption) string {
	return strings.TrimPrefix(strings.TrimSpace(l.URL), "resolve://")
}

// FillResolvedLine is resolved, what ResolveLine gave for asked, with what it
// left out taken from asked.
func FillResolvedLine(resolved, asked LineOption) LineOption {
	resolved.ProviderID = cmp.Or(resolved.ProviderID, asked.ProviderID)
	resolved.Label = cmp.Or(resolved.Label, asked.Label)
	resolved.Transcoded = resolved.Transcoded || asked.Transcoded
	resolved.MediaTransform = cmp.Or(resolved.MediaTransform, asked.MediaTransform)
	return resolved
}

// IsLoopbackHost is whether host, without a port, is this device itself.
func IsLoopbackHost(host string) bool {
	return host == "localhost" || net.ParseIP(host).IsLoopback()
}

// IsDomesticMediaURL is whether a live stream is on a mainland CDN, which is
// tried without the proxy first.
func IsDomesticMediaURL(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	for _, domain := range []string{
		"cn",
		"qingting.fm",
		"myalicdn.com",
		"hndt.com",
		"xmcdn.com",
		"ximalaya.com",
		"fm891.net",
		"alicdn.com",
	} {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	return false
}
