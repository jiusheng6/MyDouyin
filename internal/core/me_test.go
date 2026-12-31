package core

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"douyin/internal/dy"
	"douyin/internal/tiktok"
)

// selfPage is the site's page: it records the writes sent through it as
// "path form", and answers from replies by path.
type selfPage struct {
	replies map[string]string
	writes  []string
}

func (p *selfPage) Load(context.Context, string, bool) error { return nil }
func (p *selfPage) Cookies() ([]dy.Cookie, error) {
	return []dy.Cookie{{Name: "sessionid", Value: "s"}}, nil
}

func (p *selfPage) Eval(_ context.Context, js string) ([]byte, error) {
	var args []string
	_, head, _ := strings.Cut(js, "] = ")
	if err := json.NewDecoder(strings.NewReader(head)).Decode(&args); err != nil {
		return nil, err
	}
	addr, body := args[0], args[2]
	if addr == http.MethodGet || addr == http.MethodPost { // TikTok's: method, URL, body
		addr = args[1]
	}
	u, _ := url.Parse(addr)
	text := p.replies[u.Path]
	if body != "" {
		p.writes = append(p.writes, u.Path+" "+body)
	}
	var top struct {
		Code int `json:"status_code"`
	}
	_ = json.Unmarshal([]byte(text), &top)
	return json.Marshal(map[string]any{"http": 200, "status": 200, "code": top.Code, "text": text})
}

type roundTrip func(*http.Request) string

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(f(r))), Request: r}, nil
}

func TestDouyinOwnPage(t *testing.T) {
	reads := map[string]string{
		"/aweme/v1/web/user/profile/self/":        `{"status_code":0,"user":{"sec_uid":"MS4","uid":"7","nickname":"阿岚","signature":"看海","unique_id":"alan","follower_count":12,"following_count":3,"total_favorited":99,"view_history_permission":true}}`,
		"/aweme/v1/web/user/settings/":            `{"status_code":0,"recommend_visibility":1,"freq_visit_perm":false,"webcast_records":1}`,
		"/aweme/v1/web/im/user/active/config/get": `{"status_code":0,"status_switch":4}`,
	}
	c := startCore(t, Config{})
	tr := &http.Transport{}
	tr.RegisterProtocol("https", roundTrip(func(r *http.Request) string { return reads[r.URL.Path] }))
	client, err := dy.NewAt(c.env.profileDir, tr)
	if err != nil {
		t.Fatal(err)
	}
	page := &selfPage{replies: map[string]string{
		"/aweme/v1/web/commit/user/": `{"status_code":0,"toast_back_info":{"commit_status":1,"toast_msg":"审核通过后展示"}}`,
	}}
	client.SetWeb(page)
	if err := client.SaveCookies([]dy.Cookie{{Name: "sessionid", Value: "s"}}); err != nil {
		t.Fatal(err)
	}
	m := &dyMode{e: c.env, c: client}

	me, err := m.Me(t.Context())
	if err != nil || me.Name != "阿岚" || me.Handle != "alan" || me.Signature != "看海" || me.Followers != 12 || me.Likes != 99 {
		t.Fatalf("Me = %+v, %v", me, err)
	}
	name, bio := "岚", ""
	if note, err := m.EditMe(t.Context(), dy.ProfileEdit{Name: &name, Signature: &bio}); err != nil || note != "审核通过后展示" {
		t.Fatalf("EditMe = %q, %v", note, err)
	}
	set, err := m.Privacy(t.Context())
	want := []dy.PrivacySetting{
		{Key: "online_status", Value: 4, Options: []int{1, 4}},
		{Key: "recommend_visibility", Value: 1, Options: []int{0, 1}},
		{Key: "view_history_permission", Value: 1, Options: []int{1, 0}},
		{Key: "freq_visit_perm", Value: 0, Options: []int{1, 0}},
		{Key: "webcast_records", Value: 1, Options: []int{1, 0}},
	}
	if err != nil || !reflect.DeepEqual(set, want) {
		t.Fatalf("Privacy = %+v, %v", set, err)
	}
	page.replies["/aweme/v1/web/user/set/settings/"] = `{"status_code":0}`
	page.replies["/aweme/v1/web/im/user/active/config/set"] = `{"status_code":0}`
	for key, value := range map[string]int{"view_history_permission": 1, "online_status": 1} {
		if err := m.SetPrivacy(t.Context(), key, value); err != nil {
			t.Fatal(err)
		}
	}
	writes := strings.Join(page.writes, "\n")
	for _, w := range []string{
		"/aweme/v1/web/commit/user/ nickname=%E5%B2%9A&signature=",
		"/aweme/v1/web/user/set/settings/ field=view_history_permission&value=0", // 0 turns it on
		"/aweme/v1/web/im/user/active/config/set force_set_type=0&status_switch=1&user_list=%5B%5D",
	} {
		if !strings.Contains(writes, w) {
			t.Errorf("no write %q in:\n%s", w, writes)
		}
	}

	page.replies["/aweme/v1/web/commit/user/"] = `{"status_code":2095,"status_msg":"昵称修改次数已用完"}`
	if _, err := m.EditMe(t.Context(), dy.ProfileEdit{Name: &name}); err == nil || err.Error() != "昵称修改次数已用完" {
		t.Errorf("a refused edit says %v", err)
	}
}

// TikTok's answer decides what is offered: what it hides or disables is left out.
func TestTikTokOwnPage(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	client, err := tiktok.New()
	if err != nil {
		t.Fatal(err)
	}
	page := &selfPage{replies: map[string]string{
		"/api/privacy/setting/restriction/v1": `{"status_code":0,
			"privacy_settings":{"private_account":0,"comment":1,"dm_setting_others":3,"dm_setting_friends":1,"duet":0},
			"privacy_restriction":{"account":{
				"private_account":{"show_type":0},
				"comment":{"show_type":0,"values":[{"value":0,"show_type":1},{"value":1,"show_type":0},{"value":2,"show_type":0},{"value":3,"show_type":0}]},
				"dm_setting_friends":{"show_type":2,"values":[{"value":1,"show_type":0}]},
				"dm_setting_others":{"show_type":1},
				"duet":{"show_type":0}}}}`,
		"/api/upload/image/":                   `{"status_code":0,"data":{"uri":"tos/a","url_list":["https://p/a"]}}`,
		"/api/update/profile/":                 `{"status_code":0}`,
		"/api/privacy/user/settings/update/v1": `{"status_code":0}`,
	}}
	client.SetWeb(page)
	m := &ttMode{c: client}
	set, err := m.Privacy(t.Context())
	want := []dy.PrivacySetting{{Key: "private_account", Value: 0, Options: []int{1, 0}}, {Key: "comment", Value: 1, Options: []int{1, 3}}}
	if err != nil || !reflect.DeepEqual(set, want) {
		t.Fatalf("Privacy = %+v, %v", set, err)
	}
	if err := m.SetPrivacy(t.Context(), "private_account", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := m.EditMe(t.Context(), dy.ProfileEdit{Avatar: []byte("jpeg")}); err != nil {
		t.Fatal(err)
	}
	writes := strings.Join(page.writes, "\n")
	for _, w := range []string{"update/v1 field=private_account&tt_csrf_token=&value=1", "/api/upload/image/ data:image/jpeg;base64,anBlZw==", "/api/update/profile/ avatar_uri=tos%2Fa"} {
		if !strings.Contains(writes, w) {
			t.Errorf("no write %q in:\n%s", w, writes)
		}
	}
}
