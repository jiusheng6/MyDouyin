package yt

import (
	"cmp"
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	avatarCacheFilename = "youtube-avatars.json"
	avatarCacheMaxItems = 2000
	avatarResolveBudget = 2500 * time.Millisecond
	avatarResolveLimit  = 6
)

type owner struct {
	channelID string
	avatar    string
}

type avatarEntry struct {
	ChannelID string `json:"channelId,omitempty"`
	Name      string `json:"name,omitempty"`
	Avatar    string `json:"avatar"`
	UpdatedAt int64  `json:"updatedAt,omitempty"`
}

type persistedAvatarCache struct {
	Entries []avatarEntry `json:"entries"`
}

func normalizeChannelKey(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

func (c *Client) avatarCachePath() string {
	if strings.TrimSpace(c.cfg.ProfileDir) == "" {
		return ""
	}
	return filepath.Join(c.cfg.ProfileDir, avatarCacheFilename)
}

func (c *Client) loadAvatarCache() {
	path := c.avatarCachePath()
	if path == "" {
		return
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var file persistedAvatarCache
	if err := json.Unmarshal(b, &file); err != nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, e := range file.Entries {
		c.putAvatarLocked(e.ChannelID, e.Name, e.Avatar, e.UpdatedAt)
	}
}

// putAvatarLocked inserts or updates a channel avatar entry in memory.
// Caller must hold c.mu. Returns true if the cache changed.
func (c *Client) putAvatarLocked(channelID, name, avatar string, updatedAt int64) bool {
	channelID = strings.TrimSpace(channelID)
	name = strings.TrimSpace(name)
	avatar = strings.TrimSpace(avatar)
	if avatar == "" || (channelID == "" && name == "") {
		return false
	}
	if strings.HasPrefix(avatar, "//") {
		avatar = "https:" + avatar
	}
	if c.avatarsByID == nil {
		c.avatarsByID = make(map[string]avatarEntry)
	}
	if c.avatarsByName == nil {
		c.avatarsByName = make(map[string]avatarEntry)
	}
	if c.owners == nil {
		c.owners = make(map[string]owner)
	}
	if updatedAt <= 0 {
		updatedAt = c.now().Unix()
	}

	nameKey := normalizeChannelKey(name)
	if channelID == "" && nameKey != "" {
		if existing, ok := c.avatarsByName[nameKey]; ok && existing.ChannelID != "" {
			channelID = existing.ChannelID
		}
	}
	if name == "" && channelID != "" {
		if existing, ok := c.avatarsByID[channelID]; ok && existing.Name != "" {
			name = existing.Name
			nameKey = normalizeChannelKey(name)
		}
	}

	entry := avatarEntry{
		ChannelID: channelID,
		Name:      name,
		Avatar:    avatar,
		UpdatedAt: updatedAt,
	}

	changed := false
	if channelID != "" {
		if prev, ok := c.avatarsByID[channelID]; !ok || prev.Avatar != entry.Avatar || (prev.Name == "" && entry.Name != "") {
			changed = true
		}
		c.avatarsByID[channelID] = entry
	}
	if nameKey != "" {
		if prev, ok := c.avatarsByName[nameKey]; !ok || prev.Avatar != entry.Avatar || (prev.ChannelID == "" && entry.ChannelID != "") {
			changed = true
		}
		c.avatarsByName[nameKey] = entry
		c.owners[name] = owner{channelID: channelID, avatar: avatar}
	}
	return changed
}

func (c *Client) saveAvatarCache() {
	path := c.avatarCachePath()
	if path == "" {
		return
	}
	c.avatarSaveMu.Lock()
	defer c.avatarSaveMu.Unlock()

	c.mu.RLock()
	seen := make(map[string]bool, len(c.avatarsByID)+len(c.avatarsByName))
	entries := make([]avatarEntry, 0, len(c.avatarsByID)+len(c.avatarsByName))
	for _, e := range c.avatarsByID {
		key := "id:" + e.ChannelID
		if !seen[key] {
			seen[key] = true
			entries = append(entries, e)
		}
	}
	for k, e := range c.avatarsByName {
		if e.ChannelID != "" && seen["id:"+e.ChannelID] {
			continue
		}
		key := "name:" + k
		if !seen[key] {
			seen[key] = true
			entries = append(entries, e)
		}
	}
	c.mu.RUnlock()

	if len(entries) > avatarCacheMaxItems {
		slices.SortFunc(entries, func(a, b avatarEntry) int {
			return cmp.Compare(b.UpdatedAt, a.UpdatedAt)
		})
		entries = entries[:avatarCacheMaxItems]
	}

	b, err := json.Marshal(persistedAvatarCache{Entries: entries})
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, path)
}

func (c *Client) rememberAvatar(channelID, name, avatar string) {
	c.mu.Lock()
	changed := c.putAvatarLocked(channelID, name, avatar, 0)
	c.mu.Unlock()
	if changed {
		c.saveAvatarCache()
	}
}

func (c *Client) rememberSubChannels(channels []SubChannel) {
	if len(channels) == 0 {
		return
	}
	c.mu.Lock()
	changed := false
	for _, ch := range channels {
		if c.putAvatarLocked(ch.ID, ch.Name, ch.Avatar, 0) {
			changed = true
		}
	}
	c.mu.Unlock()
	if changed {
		c.saveAvatarCache()
	}
}

func (c *Client) rememberVideos(items []Video) {
	if len(items) == 0 {
		return
	}
	c.mu.Lock()
	changed := false
	for _, v := range items {
		if v.AuthorAvatar != "" && (v.ChannelID != "" || v.Author != "") {
			if c.putAvatarLocked(v.ChannelID, v.Author, v.AuthorAvatar, 0) {
				changed = true
			}
		}
	}
	c.mu.Unlock()
	if changed {
		c.saveAvatarCache()
	}
}

func (c *Client) lookupAvatar(channelID, name string) (owner, bool) {
	channelID = strings.TrimSpace(channelID)
	nameKey := normalizeChannelKey(name)
	c.mu.RLock()
	defer c.mu.RUnlock()
	if channelID != "" {
		if e, ok := c.avatarsByID[channelID]; ok && e.Avatar != "" {
			return owner{channelID: e.ChannelID, avatar: e.Avatar}, true
		}
	}
	if nameKey != "" {
		if e, ok := c.avatarsByName[nameKey]; ok && e.Avatar != "" {
			return owner{channelID: e.ChannelID, avatar: e.Avatar}, true
		}
		if o, ok := c.owners[strings.TrimSpace(name)]; ok && o.avatar != "" {
			return o, true
		}
	}
	return owner{}, false
}

// knownOwners populates missing AuthorAvatar (and ChannelID) on items from
// channels and the persistent avatar cache, asking nobody.
func (c *Client) knownOwners(items []Video, channels []SubChannel) {
	c.rememberSubChannels(channels)
	c.rememberVideos(items)
	for i := range items {
		v := &items[i]
		if o, ok := c.lookupAvatar(v.ChannelID, v.Author); ok && v.AuthorAvatar == "" {
			v.setOwner(o)
		}
	}
}

// hydrateAvatars is knownOwners, then resolves any remaining missing
// channels concurrently with bounded concurrency and a tight timeout.
func (c *Client) hydrateAvatars(ctx context.Context, items []Video, channels []SubChannel) {
	c.knownOwners(items, channels)
	type lookupTarget struct {
		key       string
		channelID string
		author    string
		videoID   string
	}
	var missing []lookupTarget
	seenKeys := make(map[string]bool)

	for i := range items {
		v := &items[i]
		if v.AuthorAvatar != "" {
			continue
		}
		if v.PlaylistID != "" && v.Author == "" && v.ChannelID == "" {
			continue
		}
		key := ""
		if strings.HasPrefix(v.ChannelID, "UC") {
			key = "id:" + v.ChannelID
		} else if nk := normalizeChannelKey(v.Author); nk != "" {
			key = "name:" + nk
		}
		if key == "" || seenKeys[key] {
			continue
		}
		seenKeys[key] = true
		missing = append(missing, lookupTarget{
			key:       key,
			channelID: v.ChannelID,
			author:    v.Author,
			videoID:   v.ID,
		})
	}
	if len(missing) == 0 {
		return
	}

	// Concurrent lightweight lookup for uncached channels.
	subCtx, cancel := context.WithTimeout(ctx, avatarResolveBudget)
	defer cancel()

	sem := make(chan struct{}, avatarResolveLimit)
	var (
		wg       sync.WaitGroup
		resMu    sync.Mutex
		resolved = make(map[string]owner, len(missing))
	)
	for _, target := range missing {
		wg.Add(1)
		go func(t lookupTarget) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-subCtx.Done():
				return
			}
			defer func() { <-sem }()

			o := c.resolveOwnerAvatar(subCtx, t.channelID, t.videoID)
			if o.avatar == "" {
				return
			}
			if o.channelID == "" {
				o.channelID = t.channelID
			}
			resMu.Lock()
			resolved[t.key] = o
			resMu.Unlock()
		}(target)
	}
	wg.Wait()

	if len(resolved) == 0 {
		return
	}

	c.mu.Lock()
	changed := false
	for _, t := range missing {
		if o, ok := resolved[t.key]; ok {
			if c.putAvatarLocked(cmp.Or(t.channelID, o.channelID), t.author, o.avatar, 0) {
				changed = true
			}
		}
	}
	c.mu.Unlock()
	if changed {
		c.saveAvatarCache()
	}

	c.knownOwners(items, nil)
}

// nameShorts gives the Shorts of 订阅 their channel's name, which their cards
// leave out. oEmbed tells it in 1 KB, where /next takes 400 (2026-12-30).
func (c *Client) nameShorts(ctx context.Context, items []Video) {
	sem := make(chan struct{}, avatarResolveLimit)
	var wg sync.WaitGroup
	for i := range items {
		v := &items[i]
		if !v.IsShort || v.Author != "" {
			continue
		}
		c.mu.RLock()
		v.Author = c.shortAuthors[v.ID]
		c.mu.RUnlock()
		if v.Author != "" {
			continue
		}
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			body, err := c.fetchPage(ctx, "/oembed?format=json&url="+url.QueryEscape("https://www.youtube.com/shorts/"+v.ID))
			var o struct {
				Author string `json:"author_name"`
			}
			if err != nil || json.Unmarshal([]byte(body), &o) != nil || o.Author == "" {
				return
			}
			v.Author = o.Author
			c.mu.Lock()
			c.shortAuthors[v.ID] = o.Author
			c.mu.Unlock()
		})
	}
	wg.Wait()
}

func (c *Client) resolveOwnerAvatar(ctx context.Context, channelID, videoID string) owner {
	// Prefer lightweight WEB /next when we have a representative video ID:
	// it returns both owner avatar and canonical channel UC ID in one call.
	if videoID != "" {
		if doc, err := c.postInnerTube(ctx, "next", map[string]any{"videoId": videoID}); err == nil {
			if o := ownerFromNextDoc(doc); o.avatar != "" {
				return o
			}
		}
	}
	if strings.HasPrefix(channelID, "UC") {
		if doc, err := c.postInnerTube(ctx, "browse", map[string]any{"browseId": channelID}); err == nil {
			var info ChannelInfo
			parseChannelHeader(doc, &info)
			if info.Avatar != "" {
				return owner{channelID: channelID, avatar: info.Avatar}
			}
		}
	}
	return owner{}
}

// FillOwners gives the videos of a signed-in feed their channel and avatar.
// Uses the persistent avatar cache first, falling back to concurrent TV/WEB
// watch-next lookups for uncached creators.
func (c *Client) FillOwners(ctx context.Context, items []Video) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	if c.cfg.PureWeb {
		c.nameShorts(ctx, items)
		c.hydrateAvatars(ctx, items, nil)
		return
	}
	if !c.hasOAuth() {
		return
	}
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	var changedMu sync.Mutex
	changed := false

	for i := range items {
		v := &items[i]
		if v.PlaylistID != "" || v.AuthorAvatar != "" || (v.Author == "" && v.ChannelID == "") {
			continue
		}
		if o, ok := c.lookupAvatar(v.ChannelID, v.Author); ok {
			v.setOwner(o)
			continue
		}
		wg.Add(1)
		go func(v *Video) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			doc, err := c.postTVInnerTube(ctx, "next", map[string]any{"videoId": v.ID})
			if err != nil {
				return
			}
			o := ownerFromNextDoc(doc)
			if o.avatar == "" {
				return
			}
			v.setOwner(o)
			c.mu.Lock()
			if c.putAvatarLocked(cmp.Or(v.ChannelID, o.channelID), v.Author, o.avatar, 0) {
				changedMu.Lock()
				changed = true
				changedMu.Unlock()
			}
			c.mu.Unlock()
		}(v)
	}
	wg.Wait()
	if changed {
		c.saveAvatarCache()
	}
}

func (v *Video) setOwner(o owner) {
	if o.avatar != "" {
		v.AuthorAvatar = o.avatar
	}
	if v.ChannelID == "" && o.channelID != "" {
		v.ChannelID = o.channelID
	}
}

// ownerFromNextDoc reads the channel avatar and ID from either a WEB
// twoColumnWatchNextResults or TV singleColumnWatchNextResults /next payload.
func ownerFromNextDoc(doc map[string]any) owner {
	if o := tvOwner(doc); o.avatar != "" {
		return o
	}
	var detail VideoDetail
	parseWatchInitialData(doc, &detail)
	if detail.AuthorAvatar != "" {
		return owner{channelID: detail.ChannelID, avatar: detail.AuthorAvatar}
	}
	return owner{}
}

// tvOwner reads the channel of a TV watch-next response.
func tvOwner(doc map[string]any) owner {
	for _, sec := range asSlice(getPath(doc, "contents", "singleColumnWatchNextResults", "results", "results", "contents")) {
		for _, it := range asSlice(getPath(sec, "itemSectionRenderer", "contents")) {
			own := asMap(getPath(it, "videoMetadataRenderer", "owner", "videoOwnerRenderer"))
			if own == nil {
				continue
			}
			o := owner{avatar: bestThumbnail(own["thumbnail"])}
			if id := asString(getPath(own, "navigationEndpoint", "browseEndpoint", "browseId")); strings.HasPrefix(id, "UC") {
				o.channelID = id
			}
			return o
		}
	}
	return owner{}
}
