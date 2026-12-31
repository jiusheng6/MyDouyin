package core

import (
	"context"
	"net/url"
	"strconv"
	"testing"
	"time"

	"douyin/internal/hg"
)

type producerHG struct {
	hg.Service
	series hg.Series
}

func (f producerHG) GetSeries(context.Context, string) (hg.Series, error) { return f.series, nil }
func (f producerHG) ListEpisodes(context.Context, string) ([]hg.Episode, error) {
	return []hg.Episode{{ID: "e1", Index: 1}}, nil
}
func (f producerHG) Search(context.Context, string, string, hg.SearchFilter) (hg.Page[hg.Series], error) {
	s := f.series
	s.Producer = "麦芽短剧"
	return hg.Page[hg.Series]{Items: []hg.Series{s}}, nil
}
func (f producerHG) ProducerWorks(_ context.Context, _, name, _ string) (hg.Person, hg.Page[hg.Series], error) {
	return hg.Person{Name: name}, hg.Page[hg.Series]{}, nil
}

// A drama's page names its 出品方; following it there lists it in 追剧, and
// its page has the drama it was opened from even when a search finds none.
func TestHongguoProducer(t *testing.T) {
	swap(t, &newHGService, func(hg.Config) (hg.Service, error) {
		return producerHG{series: hg.Series{ID: "7001", Title: "逆风飞驰", EpisodeCount: 1}}, nil
	})
	a, err := newHongguoMode(&env{profileDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	h, ctx := a.(*hongguoMode), t.Context()
	d, err := h.Detail(ctx, DetailQuery{ID: "7001"})
	if err != nil {
		t.Fatal(err)
	}
	producer, _ := d.Card.Extra["producer"].(map[string]any)
	if producer["id"] != "producer:麦芽短剧" || !d.CanFollow || d.Followed {
		t.Fatalf("detail producer = %v, canFollow %v, followed %v", producer, d.CanFollow, d.Followed)
	}
	if got, err := h.Interact(ctx, Interaction{ID: "7001", Action: "follow", On: true}); err != nil || !got.Followed {
		t.Fatalf("follow = %+v, %v", got, err)
	}
	if got, err := h.Interact(ctx, Interaction{ID: "7001", Action: "collect", On: true}); err != nil || !got.Collected || !got.Followed {
		t.Fatalf("追剧 after the follow = %+v, %v", got, err)
	}
	reopened, err := newHongguoMode(h.e)
	if err != nil {
		t.Fatal(err)
	}
	list, err := reopened.Feed(ctx, FeedQuery{Channel: "track", Filter: url.Values{"track": {"producers"}}})
	if err != nil || len(list.Items) != 1 || list.Items[0].AuthorID != "producer:麦芽短剧" || list.Items[0].Extra["kind"] != "user" {
		t.Fatalf("followed 出品方 = %+v, %v", list.Items, err)
	}
	page, err := h.Feed(ctx, FeedQuery{Channel: "author:producer:麦芽短剧"})
	if err != nil || page.Hero == nil || page.Hero.Extra["followed"] != true || len(page.Items) != 1 || page.Items[0].ID != "7001" {
		t.Fatalf("出品方 page = %+v, %v", page, err)
	}
}

// 未看完 and 已看完 split what is followed.
func TestHongguoTrackStatus(t *testing.T) {
	swap(t, &newHGService, func(hg.Config) (hg.Service, error) { return producerHG{}, nil })
	a, err := newHongguoMode(&env{})
	if err != nil {
		t.Fatal(err)
	}
	h := a.(*hongguoMode)
	for id, episode := range map[string]int{"1001": 2, "1002": 1, "1003": 0} {
		s := hg.Series{ID: id, Title: "剧" + id, EpisodeCount: 2, Finished: true}
		if _, err := h.hist.ToggleFavorite(s); err != nil {
			t.Fatal(err)
		}
		ep := hg.Episode{ID: id + "-" + strconv.Itoa(episode), Index: episode, Duration: time.Minute}
		if episode > 0 {
			if err := h.hist.RecordProgress(s, ep, 30*time.Second); err != nil {
				t.Fatal(err)
			}
		}
		if episode == 2 {
			if err := h.hist.FinishEpisode(id, ep); err != nil {
				t.Fatal(err)
			}
		}
	}
	for status, want := range map[string]int{"": 3, "all": 3, "done": 1, "unfinished": 2} {
		page, err := h.Feed(t.Context(), FeedQuery{Channel: "track", Filter: url.Values{"fold": {"1"}, "status": {status}}})
		if err != nil || len(page.Items) != want {
			t.Errorf("status %q: %d dramas, %v, want %d", status, len(page.Items), err, want)
		}
	}
}
