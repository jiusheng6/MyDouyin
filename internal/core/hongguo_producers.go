package core

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"douyin/internal/atomicfile"
)

// hgProducerPrefix leads the author id of a 出品方, which 红果 knows by name:
// only some have an account (#1651). Its page is the feed author:producer:<name>.
const hgProducerPrefix = "producer:"

// hgFollowedProducer is a 出品方 followed on this device. 红果's own follow
// asks for an account the 出品方 may not have, so none is sent there.
type hgFollowedProducer struct {
	Name       string    `json:"name"`
	Avatar     string    `json:"avatar,omitempty"`
	FollowedAt time.Time `json:"followedAt"`
}

func hgProducersFile(profileDir string) string {
	return filepath.Join(profileDir, "hongguo-producers.json")
}

func loadHGProducers(profileDir string) []hgFollowedProducer {
	var list []hgFollowedProducer
	if data, err := os.ReadFile(hgProducersFile(profileDir)); err == nil {
		_ = json.Unmarshal(data, &list)
	}
	return list
}

func (h *hongguoMode) followsProducer(name string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.ContainsFunc(h.producers, func(p hgFollowedProducer) bool { return p.Name == name })
}

func (h *hongguoMode) followProducer(name string, on bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	next := slices.DeleteFunc(slices.Clone(h.producers), func(p hgFollowedProducer) bool { return p.Name == name })
	if on {
		avatar := h.producerAvatars[name]
		next = slices.Insert(next, 0, hgFollowedProducer{Name: name, Avatar: avatar, FollowedAt: time.Now()})
	}
	if h.e.profileDir != "" {
		data, err := json.Marshal(next)
		if err != nil {
			return err
		}
		if err := atomicfile.Write(hgProducersFile(h.e.profileDir), data, 0o600); err != nil {
			return err
		}
	}
	h.producers = next
	return nil
}

// producerCard heads a 出品方's page and stands for it among those followed.
func (h *hongguoMode) producerCard(name, avatar, subtitle, signature string, followers any) MediaCard {
	return *authorHero(h.e, ModeHongguo, hgProducerPrefix+name, name, avatar, subtitle, map[string]any{
		"kind": "user", "followed": h.followsProducer(name), "canFollow": true, "signature": signature, "followers": followers,
	})
}

// producerFeed is a 出品方's page: its works, and at the top who it is.
func (h *hongguoMode) producerFeed(ctx context.Context, name, cursor string) (FeedPage, error) {
	who, page, err := h.svc.ProducerWorks(ctx, name, cursor)
	if err != nil {
		return FeedPage{}, hgError(err)
	}
	out := FeedPage{Items: h.cards(page.Items), HasMore: page.HasMore, NextCursor: hgNext(page.HasMore, page.Cursor)}
	if cursor != "" {
		return out, nil
	}
	if who.UserID == "" {
		h.addKnownWorks(&out, name)
	}
	h.mu.Lock()
	h.producerAvatars[name] = who.AvatarURL
	h.mu.Unlock()
	signature := who.Intro
	if who.UserID == "" {
		signature = "红果没有这家出品方的主页，这里是搜得到的作品"
	}
	var followers any
	if who.Followers > 0 {
		followers = who.Followers
	}
	hero := h.producerCard(name, who.AvatarURL, "出品方", signature, followers)
	out.Hero = &hero
	return out, nil
}

// addKnownWorks puts the dramas opened from this 出品方 on its page, which a
// search by its name may miss.
func (h *hongguoMode) addKnownWorks(out *FeedPage, name string) {
	h.mu.Lock()
	var ids []string
	for id, producer := range h.producerOf {
		if producer == name {
			ids = append(ids, id)
		}
	}
	h.mu.Unlock()
	slices.Sort(ids)
	for _, id := range ids {
		if s, ok := h.series.get(id); ok && !slices.ContainsFunc(out.Items, func(c MediaCard) bool { return c.ID == id }) {
			out.Items = append(out.Items, h.card(s))
		}
	}
}

// knownProducer is the 出品方 of a drama whose page was opened.
func (h *hongguoMode) knownProducer(seriesID string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.producerOf[seriesID]
}

func (h *hongguoMode) noteProducer(seriesID, name string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.producerOf[seriesID] = name
}

// trackProducers is 追剧 → 出品方, those followed.
func (h *hongguoMode) trackProducers() []MediaCard {
	h.mu.Lock()
	followed := slices.Clone(h.producers)
	h.mu.Unlock()
	out := make([]MediaCard, 0, len(followed))
	for _, p := range followed {
		out = append(out, h.producerCard(p.Name, p.Avatar, "已关注的出品方", "", nil))
	}
	return out
}

// interactFollow follows the 出品方 in.AuthorID names, or the one of the
// drama in.ID, whose page has it.
func (h *hongguoMode) interactFollow(in Interaction) (PlayActions, error) {
	name, ok := strings.CutPrefix(in.AuthorID, hgProducerPrefix)
	if !ok {
		name = h.knownProducer(in.ID)
	}
	if name == "" {
		return PlayActions{}, ErrUnsupported("没有找到这部剧的出品方")
	}
	if err := h.followProducer(name, in.On); err != nil {
		return PlayActions{}, err
	}
	return PlayActions{CanCollect: true, Collected: h.isFavorited(in.ID), CanFollow: true, Followed: in.On}, nil
}
