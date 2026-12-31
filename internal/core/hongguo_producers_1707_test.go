package core

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"douyin/internal/hg"
)

// brandHG is a 红果 whose drama's detail names its 出品方's account, works
// the account's dramas, newest first.
type brandHG struct {
	hg.Service
	works *[]string
}

func (f brandHG) GetSeries(context.Context, string) (hg.Series, error) {
	return hg.Series{ID: "7003", Title: "废土黑作坊", EpisodeCount: 1, Producer: "幻漫剧场", ProducerID: "1611"}, nil
}
func (f brandHG) ListEpisodes(context.Context, string) ([]hg.Episode, error) {
	return []hg.Episode{{ID: "e1", Index: 1}}, nil
}
func (f brandHG) Search(context.Context, string, string, hg.SearchFilter) (hg.Page[hg.Series], error) {
	return hg.Page[hg.Series]{Items: []hg.Series{{ID: "7003", Title: "废土黑作坊", Producer: "幻漫星河广西科技有限公司"}}}, nil
}
func (f brandHG) PersonWorks(context.Context, string, string) (hg.Page[hg.Series], error) {
	var page hg.Page[hg.Series]
	for _, id := range *f.works {
		page.Items = append(page.Items, hg.Series{ID: id, Title: "剧" + id})
	}
	return page, nil
}
func (f brandHG) ProducerWorks(ctx context.Context, userID, _, _ string) (hg.Person, hg.Page[hg.Series], error) {
	page, err := f.PersonWorks(ctx, userID, "")
	return hg.Person{UserID: userID, HongguoID: "208118205746", Name: "幻漫剧场", Intro: "用漫剧演绎万千故事"}, page, err
}

// A drama's 出品方 is the account 红果 names, not the company of its search
// cards; 检查更新 says what a followed one put out until its page is opened.
func TestHongguoProducerAccountAndNewDramas(t *testing.T) {
	works := []string{"7003", "7002", "7001"}
	swap(t, &newHGService, func(hg.Config) (hg.Service, error) { return brandHG{works: &works}, nil })
	a, err := newHongguoMode(&env{profileDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	h, ctx := a.(*hongguoMode), t.Context()
	d, err := h.Detail(ctx, DetailQuery{ID: "7003"})
	if err != nil {
		t.Fatal(err)
	}
	producer, _ := d.Card.Extra["producer"].(map[string]any)
	if producer["name"] != "幻漫剧场" || producer["id"] != "producer:1611:幻漫剧场" {
		t.Fatalf("detail producer = %v", producer)
	}
	id := producer["id"].(string)

	// Followed as 0.4.20 did, by name alone: its page adds the account.
	if err := h.producers.Follow(hg.Producer{Name: "幻漫剧场"}, "", true); err != nil {
		t.Fatal(err)
	}
	page, err := h.Feed(ctx, FeedQuery{Channel: "author:" + id})
	if err != nil || len(page.Items) != 3 || page.Hero.AuthorID != id || page.Hero.Extra["followed"] != true ||
		!strings.HasPrefix(page.Hero.Extra["signature"].(string), "红果号：208118205746\n") {
		t.Fatalf("出品方 page = %+v, %v", page, err)
	}

	track := func() (label string, card MediaCard) {
		list, err := h.Feed(ctx, FeedQuery{Channel: "track", Filter: url.Values{"track": {"producers"}}})
		if err != nil || len(list.Items) != 1 {
			t.Fatalf("followed 出品方 = %+v, %v", list.Items, err)
		}
		options := list.Filters[0].Options
		return options[len(options)-1].Label, list.Items[0]
	}
	check := func(want int) {
		if got, err := h.CheckUpdates(ctx); err != nil || got.Producers != want {
			t.Fatalf("检查更新 = %+v, %v, want %d 出品方", got, err, want)
		}
	}
	check(0)
	if label, card := track(); label != "出品方" || card.Extra["update"] != nil {
		t.Fatalf("nothing new shows %q, %v", label, card.Extra["update"])
	}
	works = []string{"7005", "7004", "7003", "7001"}
	check(1)
	check(1) // still unseen
	if label, card := track(); label != "出品方 · 1家上新" || card.Extra["update"] != "上新2部" {
		t.Fatalf("two new dramas show %q, %v", label, card.Extra["update"])
	}
	h.producers = hg.NewProducerStore(h.e.profileDir)
	if saved := h.producers.List(); saved[0].New != 2 || saved[0].UserID != "1611" {
		t.Fatalf("saved = %+v", saved)
	}
	if _, err := h.Feed(ctx, FeedQuery{Channel: "author:" + id}); err != nil {
		t.Fatal(err)
	}
	check(0)

	if _, err := h.Interact(ctx, Interaction{AuthorID: id, Action: "follow", On: false}); err != nil || h.producers.Follows(hg.Producer{Name: "幻漫剧场"}) {
		t.Fatalf("unfollowed = %+v, %v", h.producers.List(), err)
	}
}
