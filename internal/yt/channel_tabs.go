package yt

import (
	"context"
	"path"
	"slices"
	"strings"
)

// ChannelTab is a tab of a channel's page, named by the last part of its
// path, as in youtube.com/@BBCNews/streams.
type ChannelTab string

const (
	ChannelHome      ChannelTab = "featured"
	ChannelVideos    ChannelTab = "videos"
	ChannelShorts    ChannelTab = "shorts"
	ChannelLive      ChannelTab = "streams"
	ChannelPodcasts  ChannelTab = "podcasts"
	ChannelPlaylists ChannelTab = "playlists"
)

// channelTabParams are the browse params that open each tab. They are the
// same on every channel; posts, store and search are left out as they hold
// no videos.
var channelTabParams = map[ChannelTab]string{
	ChannelHome:      "EghmZWF0dXJlZPIGBAoCMgA=",
	ChannelVideos:    "EgZ2aWRlb3PyBgQKAjoA",
	ChannelShorts:    "EgZzaG9ydHPyBgUKA5oBAA==",
	ChannelLive:      "EgdzdHJlYW1z8gYECgJ6AA==",
	ChannelPodcasts:  "Eghwb2RjYXN0c_IGBQoDugEA",
	ChannelPlaylists: "EglwbGF5bGlzdHPyBgoKCEIGCgIQaCIA",
}

// parseChannelTabs reads the tabs a channel page offers, in its order and
// only those channelTabParams opens, and the one its content is from.
func parseChannelTabs(doc map[string]any) (tabs []ChannelTab, selected ChannelTab) {
	for _, t := range asSlice(getPath(doc, "contents", "twoColumnBrowseResultsRenderer", "tabs")) {
		tr := asMap(getPath(t, "tabRenderer"))
		u := asString(getPath(tr, "endpoint", "commandMetadata", "webCommandMetadata", "url"))
		tab := ChannelTab(path.Base(strings.TrimRight(u, "/")))
		if _, ok := channelTabParams[tab]; !ok || slices.Contains(tabs, tab) {
			continue
		}
		tabs = append(tabs, tab)
		if tr["selected"] == true {
			selected = tab
		}
	}
	return tabs, selected
}

// ChannelTab returns one tab of a channel's page: its uploads, Shorts, live
// streams, podcasts or playlists, or the shelves of its home. A tab the
// channel does not have comes back empty instead of as YouTube's fallback
// to the home tab, but for 视频: a channel without uploads of its own, as
// an artist's topic channel, shows its home there, with Tab saying so.
// Only the first page carries the channel's header and Tabs; the home tab
// is one page.
func (c *Client) ChannelTab(ctx context.Context, channelID string, tab ChannelTab, continuation string) (ChannelInfo, error) {
	params, ok := channelTabParams[tab]
	if !ok {
		tab, params = ChannelVideos, channelTabParams[ChannelVideos]
	}
	body := map[string]any{"browseId": channelID, "params": params}
	if continuation != "" {
		body = map[string]any{"continuation": continuation}
	}
	var doc map[string]any
	var err error
	if c.hasWebCookie() {
		doc, err = c.postWebAs(ctx, "browse", body, c.webCookie())
	} else {
		doc, err = c.postInnerTube(ctx, "browse", body)
	}
	if err != nil {
		return ChannelInfo{}, err
	}
	info := ChannelInfo{ID: channelID, Tab: tab}
	if continuation != "" {
		info.Videos, info.Continuation = collectVideosAndContinuation(doc)
		return info, nil
	}
	parseChannelHeader(doc, &info)
	if c.hasWebCookie() {
		info.Subscribed = tvSubscribed(doc, channelID)
	}
	c.rememberAvatar(info.ID, info.Name, info.Avatar)
	var selected ChannelTab
	info.Tabs, selected = parseChannelTabs(doc)
	if selected != "" && selected != tab {
		if tab != ChannelVideos {
			return info, nil
		}
		info.Tab = selected
	}
	info.Videos, info.Continuation = collectVideosAndContinuation(doc)
	for i := range info.Videos {
		if info.Videos[i].AuthorAvatar == "" && info.Avatar != "" {
			info.Videos[i].AuthorAvatar = info.Avatar
		}
		if info.Videos[i].ChannelID == "" && info.ID != "" {
			info.Videos[i].ChannelID = info.ID
		}
	}
	c.rememberVideos(info.Videos)
	if info.Tab == ChannelHome {
		info.Continuation = ""
	}
	return info, nil
}

// parseChannelHeader fills info from a channel page's metadata and header.
func parseChannelHeader(doc map[string]any, info *ChannelInfo) {
	if md := asMap(getPath(doc, "metadata", "channelMetadataRenderer")); md != nil {
		info.Name = asString(md["title"])
		info.Description = asString(md["description"])
		info.Avatar = bestThumbnail(md["avatar"])
		if vanity := asString(md["vanityChannelUrl"]); vanity != "" {
			if idx := strings.LastIndex(vanity, "/"); idx >= 0 {
				info.Handle = vanity[idx+1:]
			}
		}
	}
	if ph := asMap(getPath(doc, "header", "pageHeaderRenderer", "content", "pageHeaderViewModel")); ph != nil {
		if n := textOf(getPath(ph, "title", "dynamicTextViewModel", "text")); n != "" {
			info.Name = n
		}
		if av := bestThumbnail(getPath(ph, "image", "decoratedAvatarViewModel", "avatar", "avatarViewModel", "image")); av != "" {
			info.Avatar = av
		}
		if bn := bestThumbnail(getPath(ph, "banner", "imageBannerViewModel", "image")); bn != "" {
			info.Banner = bn
		}
		for _, row := range asSlice(getPath(ph, "metadata", "contentMetadataViewModel", "metadataRows")) {
			for _, part := range asSlice(getPath(row, "metadataParts")) {
				t := textOf(getPath(part, "text"))
				if strings.HasPrefix(t, "@") && info.Handle == "" {
					info.Handle = t
				} else if info.SubCountText == "" && slices.ContainsFunc([]string{"subscriber", "订阅", "訂閱", "登録者", "구독자"}, func(w string) bool { return strings.Contains(t, w) }) {
					info.SubCountText = t
				}
			}
		}
	} else if ch := asMap(getPath(doc, "header", "c4TabbedHeaderRenderer")); ch != nil {
		if n := asString(ch["title"]); n != "" {
			info.Name = n
		}
		if av := bestThumbnail(ch["avatar"]); av != "" {
			info.Avatar = av
		}
		if sc := textOf(ch["subscriberCountText"]); sc != "" {
			info.SubCountText = sc
		}
	}
}
