package dy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
)

// MusicInfo is a music by its ID, and how many posts use it (#1886).
func (c *Client) MusicInfo(musicID string) (m Music, users int64, err error) {
	var r struct {
		status
		Info *struct {
			rawMusic
			Users int64 `json:"user_count"`
		} `json:"music_info"`
	}
	if err := c.musicJSON(musicID, "/aweme/v1/web/music/detail/", "music_id="+url.QueryEscape(musicID), &r); err != nil {
		return Music{}, 0, err
	}
	if r.Info == nil {
		return Music{}, 0, fmt.Errorf("dy: music %s not found", musicID)
	}
	return r.Info.music(), r.Info.Users, nil
}

// MusicVideos pages through the posts that use a music, as Douyin's page of it
// lists them (#1886).
func (c *Client) MusicVideos(musicID string) Pager[Video] {
	var cursor int64
	return pager(func() ([]Video, bool, error) {
		var r struct {
			awemeList
			Cursor  int64 `json:"cursor"`
			HasMore int   `json:"has_more"`
		}
		q := fmt.Sprintf("music_id=%s&cursor=%d&count=18", url.QueryEscape(musicID), cursor)
		if err := c.musicJSON(musicID, "/aweme/v1/web/music/aweme/", q, &r); err != nil {
			return nil, false, err
		}
		more := r.HasMore != 0 && r.Cursor > cursor
		cursor = r.Cursor
		return videos(r.List), more, nil
	})
}

// musicJSON reads an endpoint of a music's page. Douyin's gateway answers those
// only with a uifid: a visitor's is the one that page hands out, and without
// it the app's page is asked, as for a login lacking one (getJSONOrPage).
func (c *Client) musicJSON(musicID, path, q string, v interface{ code() int }) error {
	if l := c.requestCookies(); !l.signedIn && l.uifid == "" {
		visitor, err := c.musicVisitor(musicID)
		if err == nil {
			var b []byte
			b, err = c.callWithLogin(visitor, "GET", path, q, "")
			if _, refused := errors.AsType[*GatewayForbiddenError](err); refused {
				c.forgetMusicVisitor()
			}
			err = decodeReply(path, b, err, v)
		}
		if err == nil || c.web == nil {
			return c.heldBack(err, path, q)
		}
		reflect.ValueOf(v).Elem().SetZero()
	}
	return c.heldBack(c.getJSONOrPage(path, q, v), path, q)
}

// musicVisitor is the visitor a music's page makes of a client without cookies
// (read 2026-12-31: ttwid and UIFID_TEMP), kept until refused.
func (c *Client) musicVisitor(musicID string) (login, error) {
	c.musicVisitorMu.Lock()
	defer c.musicVisitorMu.Unlock()
	if c.musicVisitorLogin.uifid != "" {
		return c.musicVisitorLogin, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), anonRegisterTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://www.douyin.com/music/"+url.PathEscape(musicID), nil)
	if err != nil {
		return login{}, err
	}
	req.Header.Set("User-Agent", ua)
	resp, err := c.http.Do(req)
	if err != nil {
		return login{}, err
	}
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	var l login
	var parts []string
	for _, ck := range resp.Cookies() {
		parts = append(parts, ck.Name+"="+ck.Value)
		if ck.Name == "UIFID_TEMP" {
			l.uifid = ck.Value
		}
	}
	if l.uifid == "" {
		return login{}, errors.New("dy: the music page gave no visitor ID")
	}
	l.cookie = strings.Join(parts, "; ")
	c.musicVisitorLogin = l
	return l, nil
}

func (c *Client) forgetMusicVisitor() {
	c.musicVisitorMu.Lock()
	c.musicVisitorLogin = login{}
	c.musicVisitorMu.Unlock()
}
