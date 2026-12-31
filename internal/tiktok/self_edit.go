package tiktok

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"

	"douyin/internal/dy"
)

// What the logged-in user changes of their own page, as TikTok's web app does
// in Edit profile and its privacy settings (read from its scripts, 2026-12-30).

// TikTok takes a name of 30 characters and a bio of 80.
const (
	MaxName      = 30
	MaxSignature = 80
)

// EditProfile changes the user's own page.
func (c *Client) EditProfile(e dy.ProfileEdit) error {
	body := url.Values{"tt_csrf_token": {c.csrfToken(http.MethodPost)}}
	if e.Name != nil {
		body.Set("nickname", *e.Name)
	}
	if e.Signature != nil {
		body.Set("signature", *e.Signature)
	}
	if e.Avatar != nil {
		uri, err := c.uploadAvatar(e.Avatar)
		if err != nil {
			return err
		}
		body.Set("avatar_uri", uri)
	}
	return c.postForm("/api/update/profile/", "", body)
}

func (c *Client) postForm(path, query string, body url.Values) error {
	b, err := c.call(http.MethodPost, path, query, body.Encode())
	if err != nil {
		return err
	}
	return checkTikTokStatus(b)
}

func (c *Client) uploadAvatar(jpeg []byte) (uri string, err error) {
	if c.getWeb() == nil {
		return "", errors.New("tiktok: no web page")
	}
	b, err := c.call(http.MethodPost, "/api/upload/image/", "", "data:image/jpeg;base64,"+base64.StdEncoding.EncodeToString(jpeg))
	if err != nil {
		return "", err
	}
	if err := checkTikTokStatus(b); err != nil {
		return "", err
	}
	var r struct {
		Data struct{ URI string }
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return "", err
	}
	if r.Data.URI == "" {
		return "", errors.New("TikTok 没有收下这张图片")
	}
	return r.Data.URI, nil
}

// privacyOptions are the settings of TikTok's web privacy page, in its order,
// and the values of each whose meaning its scripts give.
var privacyOptions = []dy.PrivacySetting{
	{Key: "private_account", Options: []int{1, 0}},
	{Key: "comment", Options: []int{0, 1, 3}},            // everyone, friends, no one
	{Key: "dm_setting_friends", Options: []int{1, 2, 3}}, // inbox, requests, don't receive
	{Key: "dm_setting_potential_connection", Options: []int{1, 2, 3}},
	{Key: "dm_setting_others", Options: []int{1, 2, 3}},
}

// Privacy reads the privacy settings TikTok lets this account change on the
// web: its answer says which it shows and the values each may take.
func (c *Client) Privacy() ([]dy.PrivacySetting, error) {
	b, err := c.read("/api/privacy/setting/restriction/v1", "")
	if err != nil {
		return nil, err
	}
	const shown = 0 // 1: disabled, 2: hidden
	type option struct {
		Value    int `json:"value"`
		ShowType int `json:"show_type"`
	}
	var r struct {
		Settings    map[string]json.RawMessage `json:"privacy_settings"`
		Restriction struct {
			Account map[string]struct {
				ShowType int      `json:"show_type"`
				Values   []option `json:"values"` // none for a plain switch
			} `json:"account"`
		} `json:"privacy_restriction"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	out := []dy.PrivacySetting{}
	for _, p := range privacyOptions {
		limit, ok := r.Restriction.Account[p.Key]
		if !ok || limit.ShowType != shown || json.Unmarshal(r.Settings[p.Key], &p.Value) != nil {
			continue
		}
		if len(limit.Values) > 0 {
			p.Options = slices.DeleteFunc(slices.Clone(p.Options), func(o int) bool { return !slices.Contains(limit.Values, option{o, shown}) })
		}
		if len(p.Options) > 0 {
			out = append(out, p)
		}
	}
	return out, nil
}

// SetPrivacy gives a setting of Privacy one of its options.
func (c *Client) SetPrivacy(key string, value int) error {
	set := url.Values{"field": {key}, "value": {strconv.Itoa(value)}, "tt_csrf_token": {c.csrfToken(http.MethodPost)}}
	if err := c.postForm("/api/privacy/user/settings/update/v1", set.Encode(), set); err != nil {
		return fmt.Errorf("TikTok 没有保存这项设置：%w", err)
	}
	return nil
}
