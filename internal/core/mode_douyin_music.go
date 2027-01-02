package core

import (
	"context"
	"log"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"douyin/internal/dy"
)

const (
	// Douyin gives some eight posts of a music a page, in an order of its own.
	musicPagesPerRead = 12
	musicPagesMax     = 30
	musicShelfAge     = 10 * time.Minute
)

// musicShelf is what has been read of the music last sorted or searched, for
// each word typed to look through without reading it all again (#2019).
type musicShelf struct {
	mu     sync.Mutex
	id     string
	since  time.Time
	hero   *MediaCard
	next   dy.Pager[dy.Video]
	videos []dy.Video
	ends   []int // len(videos) after each page read
	done   bool
	// The author the 抖音号 last searched for is of: the list leaves 抖音号 out.
	handle, handleID string
}

var douyinHandle = regexp.MustCompile(`^[A-Za-z0-9_.-]{4,}$`)

// musicFeed is the feed channel music:<id> (#1886): the posts that use a music,
// its card with extra["users"] as the first page's hero. A music that cannot
// be told of still lists its posts. The filter sort=new puts the latest first
// and q=<words> leaves the posts that have them (#2019).
func (m *dyMode) musicFeed(ctx context.Context, id, cursor string, newest bool, query string) (FeedPage, error) {
	if id == "" {
		return FeedPage{}, errBadRequest("缺少音乐 ID")
	}
	if words := musicWords(query); newest || len(words) > 0 {
		return m.musicShelfFeed(ctx, id, cursor, newest, words)
	}
	told := make(chan *MediaCard, 1)
	if cursor == "" {
		go func() { told <- m.musicCard(id) }()
	}
	cards, next, err := m.collectVideoPages(ctx, "music:"+id, cursor, func() dy.Pager[dy.Video] { return m.api().MusicVideos(id) }, 1, 3)
	if err != nil {
		return FeedPage{}, dyErr(err)
	}
	page := FeedPage{Items: cards, NextCursor: next, HasMore: next != ""}
	if cursor != "" {
		return page, nil
	}
	select {
	case <-ctx.Done():
		return FeedPage{}, ctx.Err()
	case page.Hero = <-told:
	}
	return page, nil
}

func (m *dyMode) musicCard(id string) *MediaCard {
	music, users, err := m.api().MusicInfo(id)
	if err != nil {
		log.Printf("core: douyin music %s: %v", id, err)
		return nil
	}
	return &MediaCard{Source: ModeDouyin, ID: "music:" + id, Title: music.Title, Author: music.Author,
		Cover: m.e.ImageURL(ModeDouyin, music.Cover), CoverFormat: "auto", Aspect: Aspect9x16, Extra: map[string]any{"users": users}}
}

// musicShelfFeed sorts or searches a music's posts. Douyin does neither for
// this list: music/aweme ignored every sort parameter tried (2027-01-02). So
// the latest are those of the first musicPagesPerRead pages, in one page, and
// a search reads on that many at a time, its cursor how many it has looked at.
func (m *dyMode) musicShelfFeed(ctx context.Context, id, cursor string, newest bool, words []string) (FeedPage, error) {
	from := 0
	if cursor != "" {
		n, err := strconv.Atoi(cursor)
		if err != nil || n < 0 {
			return FeedPage{}, errBadRequest("无效的翻页位置")
		}
		from = n
	}
	s := &m.music
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.id != id || time.Since(s.since) > musicShelfAge {
		s.id, s.since, s.hero, s.next = id, time.Now(), nil, m.api().MusicVideos(id)
		s.videos, s.ends, s.done = nil, nil, false
	}
	to := min(from+musicPagesPerRead, musicPagesMax)
	var readErr error
	for len(s.ends) < to && !s.done {
		if err := ctx.Err(); err != nil {
			return FeedPage{}, err
		}
		if readErr = s.read(); readErr != nil {
			break
		}
	}
	to = min(to, len(s.ends))
	var seen []dy.Video
	if from < to {
		start := 0
		if from > 0 {
			start = s.ends[from-1]
		}
		seen = s.videos[start:s.ends[to-1]]
	}
	found := slices.DeleteFunc(slices.Clone(seen), func(v dy.Video) bool { return !musicHas(v, words) })
	if len(found) == 0 && len(words) == 1 && douyinHandle.MatchString(words[0]) {
		if by := m.musicHandle(words[0]); by != "" {
			found = slices.DeleteFunc(slices.Clone(seen), func(v dy.Video) bool { return v.AuthorID != by })
		}
	}
	if readErr != nil && len(found) == 0 {
		return FeedPage{}, dyErr(readErr)
	}
	if newest {
		slices.SortStableFunc(found, func(a, b dy.Video) int { return b.Created.Compare(a.Created) })
	}
	page := FeedPage{Items: m.cards(ctx, found, false)}
	if len(words) > 0 && to < musicPagesMax && (to < len(s.ends) || !s.done) {
		page.NextCursor, page.HasMore = strconv.Itoa(to), true
	}
	if from == 0 {
		if s.hero == nil {
			s.hero = m.musicCard(id)
		}
		page.Hero = s.hero
	}
	return page, nil
}

// musicHandle is the author whose 抖音号 is handle, "" for none. Only an
// account can search for users. The shelf is locked.
func (m *dyMode) musicHandle(handle string) string {
	if m.music.handle == handle {
		return m.music.handleID
	}
	if m.testAPI == nil && !m.signedIn() {
		return ""
	}
	users, err := m.api().SearchUsers(handle)
	if err != nil {
		log.Printf("core: douyin 抖音号 in a music's posts: %v", err)
		return ""
	}
	m.music.handle, m.music.handleID = handle, ""
	for _, u := range users {
		if strings.EqualFold(u.Handle, handle) {
			m.music.handleID = u.ID
		}
	}
	return m.music.handleID
}

// read adds the next page's posts, those Douyin repeats left out.
func (s *musicShelf) read() error {
	vs, err := s.next()
	if err != nil {
		return err
	}
	if len(vs) == 0 {
		s.done = true
		return nil
	}
	for _, v := range vs {
		if !slices.ContainsFunc(s.videos, func(o dy.Video) bool { return o.ID == v.ID }) {
			s.videos = append(s.videos, v)
		}
	}
	s.ends = append(s.ends, len(s.videos))
	return nil
}

func musicWords(query string) []string {
	words := strings.Fields(strings.ToLower(query))
	for i, w := range words {
		words[i] = strings.TrimLeft(w, "@＠")
	}
	return slices.DeleteFunc(words, func(w string) bool { return w == "" })
}

// musicHas is whether v has every word in its caption, its author's name or
// 抖音号, or the ID of either.
func musicHas(v dy.Video, words []string) bool {
	text := strings.ToLower(strings.Join([]string{v.Desc, v.Author, v.AuthorHandle, v.AuthorUID, v.AuthorID, v.ID}, "\n"))
	return !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) })
}

// relatedFeed is the feed channel related:<id> (#2019): what Douyin itself
// shows beside a video, more of its kind.
func (m *dyMode) relatedFeed(ctx context.Context, id, cursor string) (FeedPage, error) {
	if id == "" {
		return FeedPage{}, errBadRequest("缺少作品 ID")
	}
	cards, next, err := m.collectVideoPages(ctx, "related:"+id, cursor, func() dy.Pager[dy.Video] { return m.api().Related(id) }, 1, 3)
	if err != nil {
		return FeedPage{}, dyErr(err)
	}
	cards = slices.DeleteFunc(cards, func(c MediaCard) bool { return c.ID == id })
	return FeedPage{Items: cards, NextCursor: next, HasMore: next != ""}, nil
}
