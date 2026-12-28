package core

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"douyin/internal/dy"
	"douyin/internal/tiktok"
)

type socialTTAPI struct {
	fakeTTAPI
	authErr error
}

func (*fakeTTAPI) Self() (dy.User, error) { return dy.User{Name: "Reader"}, nil }

func (a *socialTTAPI) Self() (dy.User, error) {
	return dy.User{Name: "Reader"}, a.authErr
}

type ttSocialBrowser struct {
	likes int
}

func (b *ttSocialBrowser) Eval(_ context.Context, page, js string, blank bool, cookies []dy.Cookie) (json.RawMessage, []dy.Cookie, error) {
	if blank || page != webHome["tiktok"] {
		return nil, nil, errors.New("wrong page")
	}
	if strings.Contains(js, "return null") && !strings.Contains(js, "const [method") {
		return json.RawMessage("null"), cookies, nil
	}
	var text string
	switch {
	case strings.Contains(js, "/api/user/list/") && tiktok.LoggedIn(cookies):
		text = `{"userList":[{"user":{"id":"6","uniqueId":"bob","nickname":"Bob","secUid":"sec6"}}]}`
	case strings.Contains(js, "/api/comment/list/reply/") && strings.Contains(js, "comment_id=8"):
		text = `{"comments":[{"cid":"9","text":"reply"}]}`
	case strings.Contains(js, "/api/comment/list/"):
		text = `{"comments":[{"cid":"8","text":"first","reply_comment_total":1,"user_digged":1}]}`
	case strings.Contains(js, "/api/comment/digg/") && strings.Contains(js, "cid=8") && tiktok.LoggedIn(cookies):
		b.likes++
		text = `{"status_code":0}`
	default:
		return nil, nil, errors.New("unexpected platform request")
	}
	raw, err := json.Marshal(map[string]any{"status": 200, "text": text})
	return raw, cookies, err
}

// Exercise the HTTP routes with an isolated cookie directory, browser stub
// and no listener. Nothing is posted to a platform.
func TestTikTokSocialHTTP(t *testing.T) {
	home := t.TempDir()
	for _, name := range []string{"APPDATA", "HOME", "XDG_CONFIG_HOME"} {
		t.Setenv(name, home)
	}
	browser := &ttSocialBrowser{}
	e := &env{token: "fixture", settings: openSettings(home + "/settings.json"), events: &events{}, bridge: &bridge{browser: browser}}
	a, err := newTTMode(e)
	if err != nil {
		t.Fatal(err)
	}
	m := a.(*ttMode)
	defer m.Close()
	fake := &socialTTAPI{}
	m.testAPI = fake
	c := &Core{env: e, modes: map[Mode]*lazyMode{ModeTikTok: {mode: ModeTikTok, a: m}}}
	c.sync = newWebDAVSync(c)
	handler := c.routes()
	const secret = "fixture-session-only"
	call := func(method, path, body string, status int, want string) {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1/"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+e.token)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if strings.Contains(w.Body.String(), secret) {
			t.Fatalf("credentials in %s", path)
		}
		if w.Code != status || !strings.Contains(w.Body.String(), want) {
			t.Fatalf("%s %s = %d %s", method, path, w.Code, w.Body)
		}
	}
	const following = "modes/tiktok/feed?channel=following_users"
	const comments = "modes/tiktok/comments"
	call("GET", following, "", 401, "need_login")
	call("POST", comments+"/like", `{"id":"123","commentId":"8","like":true}`, 401, "need_login")
	call("GET", comments+"?id=123", "", 200, `"replyCount":1`)
	call("POST", "auth/tiktok/import", "sessionid="+secret, 200, `"account":"Reader"`)
	call("GET", "auth/status", "", 200, `"signedIn":true`)
	call("GET", following, "", 200, `"id":"author:sec6"`)
	call("GET", comments+"?id=123", "", 200, `"liked":true`)
	call("GET", comments+"?id=123&replyId=8", "", 200, `"text":"reply"`)
	call("GET", comments+"?id=123&replyId=8&cursor=comments:123%23old", "", 400, "bad_request")
	call("POST", comments+"/like", `{"id":"123","commentId":"8","like":false}`, 200, `"liked":false`)
	call("POST", comments, `{"id":"123","replyId":"8","text":"sample"}`, 200, `"text":"sample"`)
	call("POST", "play/interact", `{"source":"tiktok","authorId":"sec6","action":"follow","on":true}`, 200, `"followed":true`)
	m.videos.put("123", dy.Video{ID: "123", AuthorID: "sec6", AuthorUID: "6"})
	call("POST", "play/interact", `{"source":"tiktok","id":"123","authorId":"wrong","action":"follow","on":true}`, 400, "bad_request")
	fake.authErr = errors.New(secret)
	call("POST", "auth/tiktok/verified", "", 502, "upstream")
	call("GET", "auth/status", "", 200, `"account":""`)
	fake.authErr = nil
	call("POST", "auth/tiktok/verified", "", 200, `"ok":true`)
	call("GET", "auth/status", "", 200, `"account":"Reader"`)
	call("POST", "auth/tiktok/logout", "", 200, `"ok":true`)
	call("GET", "auth/status", "", 200, `"signedIn":false`)
	call("POST", comments, `{"id":"123","text":"ignored"}`, 401, "need_login")
	if len(fake.published) != 1 || fake.published[0].ReplyID != "8" || len(fake.follows) != 1 || browser.likes != 1 {
		t.Fatal("incorrect or repeated writes")
	}
}
