package core

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"

	"douyin/internal/dy"
	"douyin/internal/tiktok"
)

// MyProfile is GET /api/v1/modes/{mode}/me: the signed-in user's own page. Its
// works are the feed channels me:posts, me:likes and me:collect, the accounts
// behind its counts me:following and me:followers, and on Douyin what it
// watched is me:history.
type MyProfile struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Handle    string `json:"handle"`
	Signature string `json:"signature"`
	Avatar    string `json:"avatar"`
	Place     string `json:"place"`
	Followers int64  `json:"followers"`
	Following int64  `json:"following"`
	Likes     int64  `json:"likes"`
	// How many UTF-16 units the platform takes.
	MaxName      int `json:"maxName"`
	MaxSignature int `json:"maxSignature"`
}

// ProfileEdit is POST /api/v1/modes/{mode}/me: what to change, the rest left out.
type ProfileEdit struct {
	Name      *string `json:"name,omitempty"`
	Signature *string `json:"signature,omitempty"`
	Avatar    []byte  `json:"avatar,omitempty"` // a square JPEG, in Base64
}

// ProfileEdited answers it. Note is the platform's own word on a change it
// took, such as that it shows once reviewed.
type ProfileEdited struct {
	Note string `json:"note"`
}

// PrivacyChange is POST /api/v1/modes/{mode}/privacy.
type PrivacyChange struct {
	Key   string `json:"key"`
	Value int    `json:"value"`
}

// PrivacySettings is GET /api/v1/modes/{mode}/privacy: the settings the
// platform lets this account change here, and no others.
type PrivacySettings struct {
	Settings []dy.PrivacySetting `json:"settings"`
}

// selfReader is a mode that says who is signed in.
type selfReader interface {
	Me(ctx context.Context) (MyProfile, error)
}

// selfManager is a mode whose signed-in user can change their own page too.
type selfManager interface {
	selfReader
	EditMe(ctx context.Context, e dy.ProfileEdit) (note string, err error)
	Privacy(ctx context.Context) ([]dy.PrivacySetting, error)
	SetPrivacy(ctx context.Context, key string, value int) error
}

func selfMode[T any](c *Core, r *http.Request) (s T, err error) {
	_, a, err := c.pathMode(r)
	if err != nil {
		return s, err
	}
	s, ok := a.(T)
	if !ok {
		return s, ErrUnsupported("该平台没有可管理的个人主页")
	}
	if !a.Auth(r.Context()).SignedIn {
		return s, ErrNeedLogin("登录后查看自己的主页")
	}
	return s, nil
}

func (c *Core) getMe(r *http.Request) (any, error) {
	s, err := selfMode[selfReader](c, r)
	if err != nil {
		return nil, err
	}
	return s.Me(r.Context())
}

func (c *Core) editMe(r *http.Request) (any, error) {
	s, err := selfMode[selfManager](c, r)
	if err != nil {
		return nil, err
	}
	var in ProfileEdit
	if err := decodeBody(r, &in); err != nil {
		return nil, err
	}
	if in.Name != nil && strings.TrimSpace(*in.Name) == "" {
		return nil, errBadRequest("昵称不能为空")
	}
	note, err := s.EditMe(r.Context(), dy.ProfileEdit{Name: in.Name, Signature: in.Signature, Avatar: in.Avatar})
	return ProfileEdited{Note: note}, err
}

func (c *Core) getPrivacy(r *http.Request) (any, error) {
	s, err := selfMode[selfManager](c, r)
	if err != nil {
		return nil, err
	}
	set, err := s.Privacy(r.Context())
	return PrivacySettings{Settings: set}, err
}

func (c *Core) setPrivacy(r *http.Request) (any, error) {
	s, err := selfMode[selfManager](c, r)
	if err != nil {
		return nil, err
	}
	var in PrivacyChange
	if err := decodeBody(r, &in); err != nil {
		return nil, err
	}
	if err := s.SetPrivacy(r.Context(), in.Key, in.Value); err != nil {
		return nil, err
	}
	return in, nil
}

func myProfile(e *env, m Mode, u dy.User, maxName, maxSignature int) MyProfile {
	return MyProfile{
		ID: u.ID, Name: u.Name, Handle: u.Handle, Signature: u.Signature, Avatar: e.ImageURL(m, u.Avatar), Place: u.Place,
		Followers: int64(u.Followers), Following: int64(u.Following), Likes: int64(u.Liked),
		MaxName: maxName, MaxSignature: maxSignature,
	}
}

func (m *dyMode) Me(context.Context) (MyProfile, error) {
	u, err := m.api().Self()
	if err != nil {
		return MyProfile{}, m.readErr(err)
	}
	m.mu.Lock()
	m.account, m.selfSecUID, m.selfAvatar = u.Name, u.ID, u.Avatar // a changed name or picture shows in the account list too
	m.mu.Unlock()
	return myProfile(m.e, ModeDouyin, u, dy.MaxName, dy.MaxSignature), nil
}

func (m *dyMode) EditMe(_ context.Context, e dy.ProfileEdit) (string, error) {
	note, err := m.c.EditProfile(e)
	return note, m.writeErr(err)
}

func (m *dyMode) Privacy(context.Context) ([]dy.PrivacySetting, error) {
	set, err := m.c.Privacy()
	return set, m.readErr(err)
}

func (m *dyMode) SetPrivacy(_ context.Context, key string, value int) error {
	return m.writeErr(m.c.SetPrivacy(key, value))
}

// Me is the 红果 account. Its interfaces give no counts of follows, fans or
// likes, so they stay 0 and the phone leaves them out (#1987).
func (h *hongguoMode) Me(context.Context) (MyProfile, error) {
	a := h.acct.CurrentAccount()
	return MyProfile{ID: a.UserID, Name: a.Name, Avatar: h.e.ImageURL(ModeHongguo, a.AvatarURL)}, nil
}

// hgMyTracks is the phone's own 红果 page (#1987), each list a tab of 追剧.
// 追更 is the dramas followed that have episodes or a season not seen yet.
var hgMyTracks = map[string]string{
	"history": "recent", "favorites": "favorites", "updates": "favorites", "reservations": "reservations", "producers": "producers",
}

func (h *hongguoMode) myFeed(ctx context.Context, list string, filter url.Values) (FeedPage, error) {
	track, ok := hgMyTracks[list]
	if !ok {
		return FeedPage{}, errNotFound("红果「我的」没有这个列表：" + list)
	}
	page, err := h.track(ctx, url.Values{"track": {track}, "status": {filter.Get("status")}})
	page.Filters = nil
	if list == "updates" {
		page.Items = slices.DeleteFunc(page.Items, func(c MediaCard) bool { return c.Extra["update"] == nil })
	}
	return page, err
}

func (m *ttMode) Me(context.Context) (MyProfile, error) {
	u, err := m.c.Self()
	if err != nil {
		return MyProfile{}, m.readErr(err)
	}
	full, err := m.c.ProfileWithHandle(u.ID, u.Handle) // the account's own answer has no bio or counts
	if err != nil {
		return MyProfile{}, m.readErr(err)
	}
	m.mu.Lock()
	m.account.Account = full.Name
	m.mu.Unlock()
	return myProfile(m.e, ModeTikTok, full, tiktok.MaxName, tiktok.MaxSignature), nil
}

func (m *ttMode) EditMe(_ context.Context, e dy.ProfileEdit) (string, error) {
	return "", m.err(m.c.EditProfile(e))
}

func (m *ttMode) Privacy(context.Context) ([]dy.PrivacySetting, error) {
	set, err := m.c.Privacy()
	return set, m.readErr(err)
}

func (m *ttMode) SetPrivacy(_ context.Context, key string, value int) error {
	return m.err(m.c.SetPrivacy(key, value))
}

// myPeople is the accounts the signed-in user follows, or those following
// them (#1986). The lists seldom say who is on air, so the rooms of those
// followed are read beside the first page: their accounts lead 关注, each with
// its room, and are left out of the pages they belong in.
func (m *dyMode) myPeople(ctx context.Context, tab, cursor string) (FeedPage, error) {
	if !m.signedIn() {
		return FeedPage{}, ErrNeedLogin("登录抖音后查看自己的主页")
	}
	secUID, err := m.selfSecUIDForFeed(ctx)
	if err != nil {
		return FeedPage{}, m.readErr(err)
	}
	var rooms []dy.Video
	var reading sync.WaitGroup
	if cursor == "" {
		reading.Go(func() {
			liveCtx, cancel := context.WithTimeout(ctx, dyFollowLiveTimeout)
			defer cancel()
			rooms, _ = m.fetchFollowLive(liveCtx) // without them the list is still whole
			rooms = slices.DeleteFunc(slices.Clone(rooms), func(r dy.Video) bool { return r.Live == nil || r.AuthorID == "" })
		})
	}
	us, next, err := m.ensureUserPages().page(ctx, "me:"+tab, cursor, func() dy.Pager[dy.User] {
		if tab == "followers" {
			return m.api().Followers(secUID)
		}
		return m.api().Following(secUID)
	})
	reading.Wait()
	if err != nil {
		if errors.Is(err, dy.ErrNeedLogin) {
			m.clearSelfSecUID()
		}
		return FeedPage{}, m.readErr(err)
	}
	m.mu.Lock()
	if cursor == "" {
		m.onAir = rooms
	}
	rooms = m.onAir
	m.mu.Unlock()
	roomOf := func(id string) int {
		return slices.IndexFunc(rooms, func(r dy.Video) bool { return r.AuthorID == id })
	}
	var live, rest []dy.User
	if tab == "following" && cursor == "" {
		for i, r := range rooms {
			u := dy.User{ID: r.AuthorID, UID: r.AuthorUID, Name: r.Author, Avatar: r.Avatar}
			if at := slices.IndexFunc(us, func(u dy.User) bool { return u.ID == r.AuthorID }); at >= 0 {
				u = us[at]
			}
			u.Live = &rooms[i]
			live = append(live, u)
		}
	}
	for _, u := range us {
		at := roomOf(u.ID)
		if at >= 0 && tab == "following" {
			continue // among live, on the first page
		}
		if at >= 0 {
			u.Live = &rooms[at]
		}
		rest = append(rest, u)
	}
	us = append(live, rest...)
	items := make([]MediaCard, 0, len(us))
	for _, u := range us {
		if u.ID == "" {
			continue
		}
		if tab == "following" {
			u.FollowStatus = max(u.FollowStatus, 1)
		}
		card := dyUserCard(m.e, m.videos, m.users, u, true)
		if u.OnAir {
			card.Badge = "直播中" // its room unknown, the account's page has it
		}
		items = append(items, card)
	}
	return FeedPage{Items: items, NextCursor: next, HasMore: next != ""}, nil
}

// myPeople is the same on TikTok, which does not say who is on air.
func (m *ttMode) myPeople(ctx context.Context, tab, cursor string) (FeedPage, error) {
	start := m.c.Following
	if tab == "followers" {
		start = m.c.Followers
	}
	us, next, err := m.people.page(ctx, "me:"+tab, cursor, start)
	if err != nil {
		return FeedPage{}, m.readErr(err)
	}
	items := make([]MediaCard, 0, len(us))
	for _, u := range us {
		extra := creatorExtra(tab == "following" || u.FollowStatus > 0, true, u.Signature, u.Followers, int64(u.Liked), int64(u.Works))
		extra["uid"], extra["handle"] = u.UID, u.Handle
		items = append(items, *authorHero(m.e, ModeTikTok, u.ID, u.Name, u.Avatar, "@"+u.Handle, extra))
	}
	return FeedPage{Items: items, NextCursor: next, HasMore: next != ""}, nil
}

// myFeed is a list of the signed-in user's own page.
func (m *ttMode) myFeed(ctx context.Context, tab, cursor string) (FeedPage, error) {
	if !m.c.HasSession() {
		return FeedPage{}, ErrNeedLogin("登录 TikTok 后查看自己的主页")
	}
	if tab == "following" || tab == "followers" {
		return m.myPeople(ctx, tab, cursor)
	}
	var start func() dy.Pager[dy.Video]
	switch {
	case tab == "collect":
		start = m.c.Collected
	case cursor == "":
		u, err := m.c.Self()
		if err != nil {
			return FeedPage{}, m.readErr(err)
		}
		start = func() dy.Pager[dy.Video] {
			if tab == "likes" {
				return m.c.Liked(u.ID)
			}
			return m.c.Posts(u.ID)
		}
	}
	vs, next, err := m.pages.page(ctx, "me:"+tab, cursor, start)
	if err != nil {
		return FeedPage{}, m.readErr(err)
	}
	return FeedPage{Items: shortCards(m.e, ModeTikTok, m.videos, vs, false, false), NextCursor: next, HasMore: next != ""}, nil
}
