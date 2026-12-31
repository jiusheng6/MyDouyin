package core

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"douyin/internal/hg"
)

// hgProducerPrefix leads the author id of a 出品方, whose page is the feed
// author:producer:<id>.
const hgProducerPrefix = "producer:"

var hgProducerAccount = regexp.MustCompile(`^(\d+):(.+)$`)

// hgProducerID is producer:<account>:<name>, or producer:<name> without an
// account.
func hgProducerID(p hg.Producer) string {
	if p.UserID == "" {
		return hgProducerPrefix + p.Name
	}
	return hgProducerPrefix + p.UserID + ":" + p.Name
}

// parseHGProducer reads what follows hgProducerPrefix in an id.
func parseHGProducer(id string) hg.Producer {
	if m := hgProducerAccount.FindStringSubmatch(id); m != nil {
		return hg.Producer{UserID: m[1], Name: m[2]}
	}
	return hg.Producer{Name: id}
}

// checkProducers is how many 出品方 followed have dramas the user has not seen.
func (h *hongguoMode) checkProducers(ctx context.Context) int {
	ctx, cancel := context.WithTimeout(ctx, hgUpdateBudget)
	defer cancel()
	return h.producers.Check(ctx, h.svc)
}

// producersLabel is 追剧's 出品方 tab, saying how many have new dramas.
func (h *hongguoMode) producersLabel() string {
	if n := hg.CountNewProducers(h.producers.List()); n > 0 {
		return fmt.Sprintf("出品方 · %d家上新", n)
	}
	return "出品方"
}

// producerCard heads a 出品方's page and stands for it among those followed.
func (h *hongguoMode) producerCard(p hg.Producer, avatar, subtitle, signature string, followers any) MediaCard {
	return *authorHero(h.e, ModeHongguo, hgProducerID(p), p.Name, avatar, subtitle, map[string]any{
		"kind": "user", "followed": h.producers.Follows(p), "canFollow": true, "signature": signature, "followers": followers,
	})
}

// producerFeed is a 出品方's page: its works, and at the top who it is.
func (h *hongguoMode) producerFeed(ctx context.Context, p hg.Producer, cursor string) (FeedPage, error) {
	who, page, err := h.svc.ProducerWorks(ctx, p.UserID, p.Name, cursor)
	if err != nil {
		return FeedPage{}, hgError(err)
	}
	out := FeedPage{Items: h.cards(page.Items), HasMore: page.HasMore, NextCursor: hgNext(page.HasMore, page.Cursor)}
	if cursor != "" {
		return out, nil
	}
	signature := "红果没有这家出品方的主页，这里是搜得到的作品"
	if who.UserID == "" {
		h.addKnownWorks(&out, p)
	} else {
		p = hg.Producer{UserID: who.UserID, Name: who.Name}
		signature = who.Intro
		if who.HongguoID != "" {
			signature = joinNonEmpty("\n", "红果号："+who.HongguoID, who.Intro)
		}
	}
	h.mu.Lock()
	h.producerAvatars[hgProducerID(p)] = who.AvatarURL
	h.mu.Unlock()
	h.producers.Saw(p, who.AvatarURL, page.Items)
	var followers any
	if who.Followers > 0 {
		followers = who.Followers
	}
	hero := h.producerCard(p, who.AvatarURL, "出品方", signature, followers)
	out.Hero = &hero
	return out, nil
}

// addKnownWorks puts the dramas opened from this 出品方 on its page, which a
// search by its name may miss.
func (h *hongguoMode) addKnownWorks(out *FeedPage, p hg.Producer) {
	h.mu.Lock()
	var ids []string
	for id, producer := range h.producerOf {
		if producer.Same(p) {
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
func (h *hongguoMode) knownProducer(seriesID string) hg.Producer {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.producerOf[seriesID]
}

func (h *hongguoMode) noteProducer(seriesID string, p hg.Producer) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.producerOf[seriesID] = p
}

// trackProducers is 追剧 → 出品方, those followed.
func (h *hongguoMode) trackProducers() []MediaCard {
	followed := h.producers.List()
	out := make([]MediaCard, 0, len(followed))
	for _, p := range followed {
		c := h.producerCard(p.Producer, p.Avatar, "已关注的出品方", "", nil)
		if p.New > 0 {
			c.Extra["update"] = fmt.Sprintf("上新%d部", p.New)
		}
		out = append(out, c)
	}
	return out
}

// interactFollow follows the 出品方 in.AuthorID names, or the one of the
// drama in.ID, whose page has it.
func (h *hongguoMode) interactFollow(in Interaction) (PlayActions, error) {
	producer := h.knownProducer(in.ID)
	if id, ok := strings.CutPrefix(in.AuthorID, hgProducerPrefix); ok {
		producer = parseHGProducer(id)
	}
	if producer.Name == "" {
		return PlayActions{}, ErrUnsupported("没有找到这部剧的出品方")
	}
	h.mu.Lock()
	avatar := h.producerAvatars[hgProducerID(producer)]
	h.mu.Unlock()
	if err := h.producers.Follow(producer, avatar, in.On); err != nil {
		return PlayActions{}, err
	}
	return PlayActions{CanCollect: true, Collected: h.isFavorited(in.ID), CanFollow: true, Followed: in.On}, nil
}
