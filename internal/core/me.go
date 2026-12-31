package core

import (
	"context"
	"net/http"
	"strings"

	"douyin/internal/dy"
	"douyin/internal/tiktok"
)

// MyProfile is GET /api/v1/modes/{mode}/me: the signed-in user's own page. Its
// works are the feed channels me:posts, me:likes and me:collect.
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

// selfManager is a mode whose signed-in user can see and change their own page.
type selfManager interface {
	Me(ctx context.Context) (MyProfile, error)
	EditMe(ctx context.Context, e dy.ProfileEdit) (note string, err error)
	Privacy(ctx context.Context) ([]dy.PrivacySetting, error)
	SetPrivacy(ctx context.Context, key string, value int) error
}

func (c *Core) selfMode(r *http.Request) (selfManager, error) {
	_, a, err := c.pathMode(r)
	if err != nil {
		return nil, err
	}
	s, ok := a.(selfManager)
	if !ok {
		return nil, ErrUnsupported("该平台没有可管理的个人主页")
	}
	if !a.Auth(r.Context()).SignedIn {
		return nil, ErrNeedLogin("登录后查看自己的主页")
	}
	return s, nil
}

func (c *Core) getMe(r *http.Request) (any, error) {
	s, err := c.selfMode(r)
	if err != nil {
		return nil, err
	}
	return s.Me(r.Context())
}

func (c *Core) editMe(r *http.Request) (any, error) {
	s, err := c.selfMode(r)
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
	s, err := c.selfMode(r)
	if err != nil {
		return nil, err
	}
	set, err := s.Privacy(r.Context())
	return PrivacySettings{Settings: set}, err
}

func (c *Core) setPrivacy(r *http.Request) (any, error) {
	s, err := c.selfMode(r)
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

// myFeed is a list of the signed-in user's own page.
func (m *ttMode) myFeed(ctx context.Context, tab, cursor string) (FeedPage, error) {
	if !m.c.HasSession() {
		return FeedPage{}, ErrNeedLogin("登录 TikTok 后查看自己的主页")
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
