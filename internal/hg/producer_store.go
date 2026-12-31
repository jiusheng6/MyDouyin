package hg

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"douyin/internal/atomicfile"
)

// Producer is a 出品方: the account 红果 gives a drama's (#1707), or where
// it gives none, the company its search cards name (#1651), UserID "".
type Producer struct {
	UserID string `json:"userId,omitempty"`
	Name   string `json:"name"`
}

// Same is whether p and q are one 出品方: one followed before its account was
// known has only the name.
func (p Producer) Same(q Producer) bool {
	return p.Name == q.Name || p.UserID != "" && p.UserID == q.UserID
}

// FollowedProducer is a 出品方 followed on this device. 红果's own follow
// asks for an account the 出品方 may not have, so none is sent there.
type FollowedProducer struct {
	Producer
	Avatar     string    `json:"avatar,omitempty"`
	FollowedAt time.Time `json:"followedAt"`
	// Seen are the newest dramas its page showed the user, or had when 检查更新
	// first read it, and New how many came out before them since (#1707).
	Seen []string `json:"seen,omitempty"`
	New  int      `json:"new,omitempty"`
}

// ProducerStore keeps the 出品方 followed, newest first. A nil one has none.
type ProducerStore struct {
	mu   sync.Mutex
	path string
	list []FollowedProducer
}

// NewProducerStore reads the 出品方 followed in profileDir; an empty one keeps
// them in memory only.
func NewProducerStore(profileDir string) *ProducerStore {
	s := &ProducerStore{}
	if profileDir != "" {
		s.path = filepath.Join(profileDir, "hongguo-producers.json")
		if data, err := os.ReadFile(s.path); err == nil {
			_ = json.Unmarshal(data, &s.list)
		}
	}
	return s
}

func (s *ProducerStore) List() []FollowedProducer {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.list)
}

func (s *ProducerStore) Follows(p Producer) bool {
	return p.Name != "" && slices.ContainsFunc(s.List(), func(f FollowedProducer) bool { return f.Same(p) })
}

// Follow follows p, shown with avatar, or unfollows it.
func (s *ProducerStore) Follow(p Producer, avatar string, on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := slices.DeleteFunc(slices.Clone(s.list), func(f FollowedProducer) bool { return f.Same(p) })
	if on {
		next = slices.Insert(next, 0, FollowedProducer{Producer: p, Avatar: avatar, FollowedAt: time.Now()})
	}
	return s.saveLocked(next)
}

// saveLocked is called with s.mu held.
func (s *ProducerStore) saveLocked(next []FollowedProducer) error {
	if s.path != "" {
		data, err := json.Marshal(next)
		if err != nil {
			return err
		}
		if err := atomicfile.Write(s.path, data, 0o600); err != nil {
			return err
		}
	}
	s.list = next
	return nil
}

// Saw records that the user opened the page of p, now with works.
func (s *ProducerStore) Saw(p Producer, avatar string, works []Series) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := slices.Clone(s.list)
	i := slices.IndexFunc(next, func(f FollowedProducer) bool { return f.Same(p) })
	if i < 0 {
		return
	}
	next[i].Producer, next[i].Avatar = p, avatar
	next[i].Seen, next[i].New = seriesIDs(works), 0
	_ = s.saveLocked(next)
}

func seriesIDs(works []Series) []string {
	ids := make([]string, len(works))
	for i, s := range works {
		ids[i] = s.ID
	}
	return ids
}

// producerLoads is how many 出品方 Check reads at once.
const producerLoads = 4

// Check reads the newest dramas of each 出品方 followed that has an account,
// and is how many have some the user has not seen.
func (s *ProducerStore) Check(ctx context.Context, svc Service) int {
	followed := s.List()
	works := make([][]string, len(followed))
	var wg sync.WaitGroup
	for worker := range producerLoads {
		wg.Go(func() {
			for i := worker; i < len(followed); i += producerLoads {
				if id := followed[i].UserID; id != "" {
					page, _ := svc.PersonWorks(ctx, id, "")
					works[i] = seriesIDs(page.Items)
				}
			}
		})
	}
	wg.Wait()

	s.mu.Lock()
	defer s.mu.Unlock()
	next := slices.Clone(s.list) // followed or opened meanwhile
	for i, ids := range works {
		at := slices.IndexFunc(next, func(f FollowedProducer) bool { return f.Same(followed[i].Producer) })
		if at < 0 || len(ids) == 0 {
			continue
		}
		p := &next[at]
		if len(p.Seen) == 0 {
			p.Seen = ids
		}
		p.New = slices.IndexFunc(ids, func(id string) bool { return slices.Contains(p.Seen, id) })
		if p.New < 0 { // a whole page of them
			p.New = len(ids)
		}
	}
	_ = s.saveLocked(next)
	return CountNewProducers(next)
}

// CountNewProducers is how many of ps have dramas the user has not seen.
func CountNewProducers(ps []FollowedProducer) (n int) {
	for _, p := range ps {
		if p.New > 0 {
			n++
		}
	}
	return n
}
