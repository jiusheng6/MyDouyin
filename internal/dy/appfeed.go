package dy

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"douyin/internal/media"

	oadapters "github.com/margbug01/opendy/adapters"
	"github.com/margbug01/opendy/adapters/httptransport"
	osdk "github.com/margbug01/opendy/sdk"
	omodel "github.com/margbug01/opendy/sdk/model"
)

// appFeed serves Douyin's App (aid=1128) recommendation feed through the opendy
// SDK, personalized to the login in use. It is separate from the web feed: it
// mixes 图文 in-stream and keeps a session (pull_type, recent_gids, cursor) that
// the web /tab/feed/ does not have.
type appFeed struct {
	client *osdk.Client
	room   func(ctx context.Context, roomID, secUID string) (Video, error) // a room on air by its ID, with its web_rid

	mu      sync.Mutex
	session *osdk.FeedSession
	login   string // the login session belongs to
}

// appFeedEmptyPages is how many pages in a row may bring nothing to show
// before the list stops: App 推荐 never ends, so it stops with the reason,
// where 同城 may have run out (#1777).
const appFeedEmptyPages = 8

// sessionFor is the feed of the login cookies hold. Another login starts its
// own, so a list opened before the change goes on as the new one.
func (f *appFeed) sessionFor(cookies []Cookie) *osdk.FeedSession {
	m := make(map[string]string, len(cookies))
	for _, ck := range cookies {
		m[ck.Name] = ck.Value
	}
	login := m["sessionid"] + "|" + m["sid_tt"]
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.session == nil || login != f.login {
		_ = f.client.SetSession(osdk.SessionFromCookies(m, "")) // fails only with a session store, which it has none of
		f.session, f.login = f.client.NewFeedSession(), login
	}
	return f.session
}

// page is the feed's next videos, or with refresh a new batch from the top.
func (f *appFeed) page(cookies []Cookie, refresh bool) ([]Video, error) {
	s := f.sessionFor(cookies)
	next := s.Next
	if refresh && s.Snapshot().Started {
		next = s.Refresh
	}
	for range appFeedEmptyPages {
		p, err := next(context.Background())
		if err != nil {
			return nil, appFeedError("App 推荐", err)
		}
		if vs := f.videos(p.Items); len(vs) > 0 {
			return vs, nil
		}
		next = s.Next
	}
	return nil, appFeedError("App 推荐", osdk.ErrEmptyResponse)
}

// appFeedError is what the user reads for err from the App's list named, whose
// own text names the SDK's English status. Douyin's verification page is the web's and does not lift
// what it holds back from the App, so that points to 推荐 instead.
func appFeedError(list string, err error) error {
	log.Printf("dy: %s: %v", list, err)
	switch {
	case errors.Is(err, osdk.ErrNeedLogin):
		return ErrNeedLogin
	case errors.Is(err, osdk.ErrVerifyRequired), errors.Is(err, osdk.ErrRateLimited):
		return fmt.Errorf("抖音暂时限制了「%s」，请稍后再试，或先看「推荐」", list)
	case errors.Is(err, osdk.ErrTransport):
		return fmt.Errorf("连不上抖音的「%s」，请检查网络后重试", list)
	}
	return fmt.Errorf("抖音没有给出「%s」，请稍后再试，或先看「推荐」", list)
}

// appFeedSource builds the App feed once. It sends through the client's own
// transport, and keeps its anonymous device beside cookies.json.
func (c *Client) appFeedSource() (*appFeed, error) {
	c.appFeedMu.Lock()
	defer c.appFeedMu.Unlock()
	if c.appFeed != nil {
		return c.appFeed, nil
	}
	file, err := c.cookieFilePath()
	if err != nil {
		return nil, err
	}
	sdk, err := oadapters.NewClient(filepath.Join(filepath.Dir(file), "opendy-device.json"), osdk.Options{
		Transport: httptransport.NewWithClient(c.http), RetryAttempts: 2,
	})
	if err != nil {
		return nil, err
	}
	c.appFeed = &appFeed{client: sdk, room: c.liveRoomReflowPreview}
	return c.appFeed, nil
}

// AppRecommend pages through the App's recommendations, each page as the login
// in use then. A new pager starts with a new batch, as the App's refresh does.
func (c *Client) AppRecommend() Pager[Video] {
	refresh := true
	return func() ([]Video, error) {
		f, err := c.appFeedSource()
		if err != nil {
			return nil, err
		}
		vs, err := f.page(c.CurrentCookies(), refresh)
		if err == nil {
			refresh = false
		}
		return vs, err
	}
}

// appRoomWait is how long a page waits for its rooms' addresses.
const appRoomWait = 3 * time.Second

// videos decodes a page's entries. The App may give a live room without the
// web_rid that its chat, 弹幕 and address on live.douyin.com go by, so that is
// asked for; a room it is not found for still plays.
func (f *appFeed) videos(items []omodel.Aweme) []Video {
	vs := appVideos(items)
	ctx, cancel := context.WithTimeout(context.Background(), appRoomWait)
	defer cancel()
	var wg sync.WaitGroup
	if f.room == nil {
		return vs
	}
	for _, v := range vs {
		if v.Live == nil || v.Live.WebRID != "" || v.Live.RoomID == "" {
			continue
		}
		wg.Go(func() {
			r, err := f.room(ctx, v.Live.RoomID, v.AuthorID)
			if err != nil {
				log.Printf("dy: web_rid of live room %s: %v", v.Live.RoomID, err)
				return
			}
			if r.Live == nil {
				return
			}
			v.Live.WebRID, v.Live.OwnerID = r.Live.WebRID, cmp.Or(v.Live.OwnerID, r.Live.OwnerID)
		})
	}
	wg.Wait()
	return vs
}

// appVideos decodes the App's entries as the web's lists are (videos), leaving
// out live rooms without the HLS address their cards play from.
func appVideos(items []omodel.Aweme) []Video {
	var out []Video
	for _, it := range items {
		for _, v := range videos([]aweme{webAweme(it)}) {
			if v.Live != nil && v.Live.HLS == "" {
				continue
			}
			if v.Live != nil && v.Live.RoomID == "" && it.LiveRoom.RoomID != 0 {
				v.Live.RoomID = strconv.FormatInt(it.LiveRoom.RoomID, 10)
				v.ID = "live:" + v.Live.RoomID
			}
			if v.Live == nil {
				v.AuthorHandle = it.Author.Handle()
			}
			out = append(out, v)
		}
	}
	return out
}

// webAweme is an App entry in the shape the web's API gives it.
func webAweme(a omodel.Aweme) aweme {
	var w aweme
	w.ID, w.Desc, w.Created, w.Type, w.Ads = a.ID, a.Desc, a.CreateTime, int(a.AwemeType), a.IsAd
	if a.Digged {
		w.Digged = 1
	}
	if a.Collected {
		w.Saved = 1
	}
	w.Risk.Content, w.Place = a.RiskNotice, a.IPLabel
	w.Author.Nickname, w.Author.UID, w.Author.SecUID = a.Author.Nickname, a.Author.UID, a.Author.SecUID
	w.Author.Avatar, w.Author.FollowStatus = oneURL(a.Author.AvatarURL), int(a.Author.FollowStatus)
	w.Stats.Likes, w.Stats.Comments = int(a.Stats.DiggCount), int(a.Stats.CommentCount)
	w.Stats.Collects, w.Stats.Shares = int(a.Stats.CollectCount), int(a.Stats.ShareCount)
	if a.LiveRoom != nil {
		alloc(&w.Room).Raw = a.LiveRoom.RawData
	}
	if v := a.Video; v != nil {
		w.Video.Duration, w.Video.Meta = int(cmp.Or(v.Duration, a.Duration)), v.Meta
		w.Video.Cover, w.Video.Origin = oneURL(v.CoverURL), oneURL(v.OriginCoverURL)
		w.Video.PlayAddr = appAddr(v.PlayAddr)
		if t := v.SeekPreview; t != nil {
			w.Video.Thumbs = []media.BigThumb{{N: int(t.Count), URLs: t.URLs, Cols: int(t.Cols), Rows: int(t.Rows),
				W: int(t.Width), H: int(t.Height), Interval: t.Interval}}
		}
		for i, s := range v.Streams {
			g := grow(&w.Video.Gears, i)
			g.Name, g.Format, g.Addr = s.GearName, s.Format, appAddr(s)
			if s.IsH265 {
				g.H265 = 1
			}
		}
	}
	if al := a.PhotoAlbum; al != nil {
		for i, p := range al.Photos {
			im := grow(&w.Images, i)
			im.URLs, im.W, im.H = p.URLs, int(p.Width), int(p.Height)
			for _, u := range p.DownloadURLs { // Douyin's watermarked ones, where it gives no clean ones
				if !strings.Contains(u, "-water-") {
					im.CleanDownload = append(im.CleanDownload, u)
				}
			}
			if lv := p.LiveVideo; lv != nil {
				clip := alloc(&im.Video)
				clip.PlayAddr, clip.Duration = appAddr(lv.PlayAddr), int(lv.Duration)
				for j, s := range lv.Streams {
					g := grow(&clip.Gears, j)
					g.Addr = appAddr(s)
					if s.IsH265 {
						g.H265 = 1
					}
				}
			}
		}
	}
	music := a.Music
	if a.PhotoAlbum != nil {
		music = cmp.Or(a.PhotoAlbum.Music, music)
	}
	if music != nil {
		m := alloc(&w.Music)
		m.Title, m.Author, m.PlayURL = music.Title, music.Author, addr{URLs: music.PlayURLs}
		if music.ID != 0 {
			m.ID = flexID(strconv.FormatInt(music.ID, 10))
		}
	}
	if m := a.Mix; m != nil {
		x := alloc(&w.Mix)
		x.ID, x.Name, x.Statis.Episode, x.Statis.Updated = m.MixID, m.MixName, int(m.Episode), int(m.UpdatedTo)
	}
	if s := a.Series; s != nil {
		x := alloc(&w.Series)
		x.ID, x.Name, x.Stats.Episode, x.Stats.Updated = flexID(s.SeriesID), s.Name, int(s.Episode), int(s.UpdatedTo)
	}
	for i, c := range a.Chapters {
		x := grow(&w.ChapterList, i)
		x.Desc, x.Timestamp = c.Desc, c.Timestamp
	}
	for i, c := range a.CoCreators {
		x := grow(&w.Cooperation.CoCreators, i)
		x.UID, x.SecUID, x.Nickname, x.Avatar = c.UID, c.SecUID, c.Nickname, oneURL(c.AvatarURL)
		x.Role, x.FollowStatus = c.RoleTitle, int(c.FollowStatus)
	}
	for _, e := range a.TextExtras {
		w.Extra = append(w.Extra, commentExtra{Start: int(e.Start), End: int(e.End), Type: int(e.Type), SecUID: e.SecUID})
	}
	return w
}

func oneURL(u string) addr {
	if u == "" {
		return addr{}
	}
	return addr{URLs: []string{u}}
}

func appAddr(s omodel.PlayStream) addr {
	return addr{URLs: s.URLs, W: int(s.Width), H: int(s.Height), Size: s.DataSize}
}

// alloc and grow fill in aweme's parts, whose types have no names.
func alloc[T any](p **T) *T {
	*p = new(T)
	return *p
}

func grow[T any](s *[]T, i int) *T {
	var zero T
	*s = append(*s, zero)
	return &(*s)[i]
}
