package core

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/netproxy"
)

const pandaAuthURL = "/api/v1/auth/live/pandalive"

func TestLivePandaWebAuth(t *testing.T) {
	const (
		feed   = "/api/v1/modes/live/feed?channel="
		secret = "fictional-login-cookie"
		avatar = "https://cdn.pandalive.co.kr/avatar.jpg"
		cover  = "https://cdn.pandalive.co.kr/cover.jpg"
		hls    = "https://test.playback.live-video.net/show/index.m3u8?secret=private-media"
	)
	keyPath := filepath.Join(t.TempDir(), "key")
	key := bytes.Repeat([]byte{42}, 32)
	if err := os.WriteFile(keyPath, []byte(hex.EncodeToString(key)+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MYDOUYIN_PANDA_KEY_FILE", keyPath)
	t.Setenv("MYDOUYIN_WEB_PASSWORD", "test-only")
	room := map[string]any{
		"userId": "host", "userIdx": 42, "userNick": "Host", "isAdult": true, "user": 101,
		"isLive": true, "type": "free", "userImg": avatar, "thumbUrl": cover, "title": "Music", "startTime": "2027-01-02 20:30:00",
	}
	list := []any{map[string]any{"userId": "host", "userIdx": 42, "userNick": "Host", "media": room}}
	var verified, deny, unavailable, silent atomic.Bool
	var guests atomic.Int32 // answers left that treat the login as a guest
	var bookmarked atomic.Bool
	var watches, logins atomic.Int32
	var funds, sponsors atomic.Int64
	swap(t, &newLiveHTTPClient, func(*netproxy.Resolver) *http.Client {
		return &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			cookie := r.Header.Get("Cookie")
			if cookie != "" && (r.URL.Host != "api.pandalive.co.kr" || cookie != "sessKey="+secret) {
				t.Error("cookie leaked to media or wrong platform")
			}
			switch r.URL.Path {
			case "/v1/member/login_info":
				logins.Add(1)
				if unavailable.Load() {
					return nil, errors.New("sensitive " + secret)
				}
				if silent.Load() {
					return jsonHTTPResp(map[string]any{"result": true}), nil
				}
				member := cookie != "" && !deny.Load() && guests.Add(-1) < 0
				return jsonHTTPResp(map[string]any{"result": true, "loginInfo": map[string]any{
					"userInfo": map[string]any{"isLogin": member, "id": "reader", "nick": "Reader", "isAdult": verified.Load(), "coinHave": funds.Load()},
				}}), nil
			case "/v1/live/index":
				if r.FormValue("adultType") == "Y" && (cookie == "" || !verified.Load() || r.FormValue("searchVal") != "music" || r.FormValue("offset") != "24") {
					t.Error("age filter requested without authorization or with wrong pagination")
				}
				return jsonHTTPResp(map[string]any{"result": true, "list": []any{room}, "page": map[string]int{"total": 55}}), nil
			case "/v1/member/bj":
				if cookie != "" && r.FormValue("userId") == "host" && r.FormValue("info") == "media fanGrade" {
					return jsonHTTPResp(map[string]any{
						"result": true, "bjInfo": map[string]any{"idx": 42, "id": "host", "nick": "Host"},
						"media": room, "fanGrade": []map[string]int{{"level": 2, "coin": 130, "expDay": 30}},
					}), nil
				}
				if cookie == "" || r.FormValue("userId") != "host" || r.FormValue("info") != "bookmark" {
					t.Error("wrong bookmark target or missing login")
				}
				return jsonHTTPResp(map[string]any{"result": true, "bjInfo": map[string]any{"idx": 42, "id": "host"}, "isBookmark": bookmarked.Load()}), nil
			case "/v1/bookmark/add", "/v1/bookmark/delete":
				add := r.URL.Path == "/v1/bookmark/add"
				key := "userIdx"
				if !add {
					key = "userIdx[]"
				}
				if cookie == "" || r.FormValue(key) != "42" || bookmarked.Swap(add) == add {
					t.Fatal("unexpected or duplicate bookmark write")
				}
				return jsonHTTPResp(map[string]bool{"result": true}), nil
			case "/v1/live/bookmark", "/v1/live/bj_list":
				if r.URL.Path == "/v1/live/bookmark" && cookie == "" {
					t.Error("guest requested private bookmarks")
				}
				return jsonHTTPResp(map[string]any{"result": true, "list": list}), nil
			case "/v1/live/play":
				watches.Add(1)
				if room["isPw"] == true && r.FormValue("password") != "0031" {
					return jsonHTTPResp(map[string]any{"result": false, "message": "private " + r.FormValue("password")}), nil
				}
				if cookie == "" || !verified.Load() {
					t.Error("unauthorized viewing attempt")
				}
				if r.FormValue("action") == "spon" {
					if r.FormValue("heart") != "130" || r.FormValue("userId") != "42" {
						t.Error("wrong sponsorship")
					}
					sponsors.Add(1)
				}
				if room["type"] == "fan" && sponsors.Load() == 0 {
					return jsonHTTPResp(map[string]any{"result": false, "errorData": map[string]any{"code": "needFan", "info": map[string]any{"needCoin": 130}}}), nil
				}
				return jsonHTTPResp(map[string]any{"result": true, "playMode": "play", "media": room, "playList": map[string]any{"hls": []any{map[string]string{"url": hls}}}}), nil
			case "/show/part.ts":
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"video/mp2t"}}, Body: io.NopCloser(strings.NewReader("segment")), Request: r}, nil
			case "/show/index.m3u8", "/show/high.m3u8", "/show/low.m3u8":
				body := "#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXTINF:4,\npart.ts\n"
				if r.URL.Path == "/show/index.m3u8" {
					body = "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=2100000,RESOLUTION=1280x720\nlow.m3u8\n#EXT-X-STREAM-INF:BANDWIDTH=4300000,RESOLUTION=1920x1080\nhigh.m3u8\n"
				}
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/vnd.apple.mpegurl"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
			default:
				t.Errorf("unexpected request path %q", r.URL.Path)
				return nil, errors.New("unexpected request")
			}
		})}
	})
	c := startCore(t, Config{})
	reset := func() {
		c.profileMu.Lock()
		defer c.profileMu.Unlock()
		c.lazyModeOf(ModeLive).reset()
	}
	resp, err := http.Get(c.Info().APIBaseURL + pandaAuthURL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatalf("anonymous status %d", resp.StatusCode)
	}
	var page FeedPage
	if call(t, c, "GET", feed+"rec_pandalive", nil, &page) != 200 || len(page.Items) != 1 {
		t.Fatal("missing public catalog")
	}
	card := page.Items[0]
	if card.Extra["locked"] != true || card.Extra["isAdult"] != true || card.Cover != "" || card.Extra["avatar"] != "" || card.Extra["rawCover"] != nil || card.Title == "Music" {
		t.Fatalf("guest preview not redacted: %+v", card)
	}
	play := PlayRequest{Source: ModeLive, ID: "pandalive:host", Extra: map[string]any{"verified": true}}
	checkDenied := func() {
		t.Helper()
		if call(t, c, "GET", feed+"adult_pandalive", nil, nil) != 401 || call(t, c, "POST", "/api/v1/play", play, nil) != 401 || watches.Load() != 0 {
			t.Fatal("unverified guest could access rated media")
		}
	}
	checkDenied()
	if call(t, c, "GET", feed+"following_pandalive", nil, nil) != 401 {
		t.Fatal("guest could access private bookmarks")
	}
	const interact = "/api/v1/play/interact"
	bookmark := Interaction{Source: ModeLive, ID: "pandalive:host", Action: "panda_bookmark_add"}
	if call(t, c, "POST", interact, bookmark, nil) != 401 {
		t.Fatal("guest bookmark write accepted")
	}
	local := Interaction{Source: ModeLive, ID: bookmark.ID, Action: "panda_local_status", On: true}
	var localResult PlayActions
	if call(t, c, "POST", interact, local, &localResult) != 200 || !localResult.CanFollow || localResult.Followed || watches.Load() != 0 {
		t.Fatal("local check should be read-only and independent of platform login")
	}
	local.ID = "douyin:123"
	if call(t, c, "POST", interact, local, nil) != 400 {
		t.Fatal("PandaLive status accepted a different platform")
	}
	login := map[string]any{"cookies": []any{
		map[string]string{"domain": "unrelated.test", "name": "forbidden", "value": "other"},
		map[string]string{"domain": ".pandalive.co.kr", "name": "sessKey", "value": secret},
	}, "verified": true}
	var st pandaAuthState
	if call(t, c, "POST", pandaAuthURL, login, &st) != 200 || !st.SignedIn || st.Verified || st.Account != "Reader" {
		t.Fatalf("wrong unverified account: %+v", st)
	}
	checkDenied()
	verified.Store(true)
	if call(t, c, "POST", pandaAuthURL, map[string]string{"cookie": "Cookie: sessKey=" + secret}, &st) != 200 || !st.Verified {
		t.Fatal("authorized account was not recognized")
	}
	file := filepath.Join(c.env.profileDir, "pandalive-web.sealed")
	sealed, err := os.ReadFile(file)
	if err != nil || len(sealed) == 0 || bytes.Contains(sealed, []byte(secret)) {
		t.Fatal("login was not sealed")
	}
	reset()
	if err := os.WriteFile(keyPath, key, 0600); err != nil {
		t.Fatal(err)
	}
	unavailable.Store(true)
	var reply json.RawMessage
	if call(t, c, "GET", pandaAuthURL, nil, &reply) != 502 || bytes.Contains(reply, []byte(secret)) {
		t.Fatal("temporary failure not sanitized")
	}
	unavailable.Store(false)
	if call(t, c, "GET", pandaAuthURL, nil, &st) != 200 || !st.Verified || logins.Load() != 4 || st.Balance != nil {
		t.Fatalf("persistent login not revalidated: %+v", st)
	}
	var balance pandaAuthState
	if call(t, c, "GET", pandaAuthURL+"?balance=1", nil, &balance) != 200 || !balance.SignedIn || balance.Balance == nil || *balance.Balance != 0 {
		t.Fatalf("expected an explicit zero on demand: %+v", balance)
	}
	for _, channel := range []string{"adult_pandalive&cursor=2&filter=q%3Dmusic", "following_pandalive"} {
		page = FeedPage{}
		if call(t, c, "GET", feed+channel, nil, &page) != 200 || len(page.Items) != 1 {
			t.Fatalf("missing %s", channel)
		}
		card = page.Items[0]
		if card.Extra["pandaLocal"] != false || (channel == "following_pandalive") != (card.Extra["pandaBookmarked"] == true) {
			t.Fatalf("mixed up local and website state for %s", channel)
		}
		if card.ID != "pandalive:host" || card.Extra["isAdult"] != true || card.Extra["locked"] == true || card.Extra["online"] != float64(101) || !strings.Contains(card.Extra["avatar"].(string), "avatar.jpg") {
			t.Fatalf("missing account metadata: %+v", card)
		}
	}
	// The sidebar says how long a followed room has been on air, and the desktop asks here.
	var one struct{ Card MediaCard }
	if call(t, c, "GET", "/api/v1/modes/live/detail?id=pandalive:host", nil, &one) != 200 {
		t.Fatal("missing detail")
	}
	for _, card := range []MediaCard{card, one.Card} {
		if card.Extra["startedAt"] != "2027-01-02T20:30:00+09:00" {
			t.Fatalf("on air since %v", card.Extra["startedAt"])
		}
	}
	for _, op := range []string{"status", "add", "add", "status", "remove", "remove"} {
		bookmark.Action = "panda_bookmark_" + op
		var act PlayActions
		if call(t, c, "POST", interact, bookmark, &act) != 200 || !act.CanFollow || act.Followed != bookmarked.Load() || (op != "status" && act.Followed != (op == "add")) {
			t.Fatalf("bookmark %s: %+v", op, act)
		}
	}
	bookmark.ID = "douyin:123"
	if call(t, c, "POST", interact, bookmark, nil) != 400 {
		t.Fatal("accepted wrong platform")
	}
	var sess PlaySession
	for _, q := range []string{"", "720", "auto"} {
		play.Quality = q
		if call(t, c, "POST", "/api/v1/play", play, &sess) != 200 || len(sess.Qualities) != 3 || !strings.Contains(sess.AuthorAvatar, "avatar.jpg") || !sess.Danmaku.Supported || strings.Contains(sess.StreamURL, "private-media") {
			t.Fatalf("missing quality, avatar or chat for %q", q)
		}
		idx := map[string]int{"": 0, "720": 1, "auto": 2}[q]
		if !sess.Qualities[idx].Active {
			t.Fatalf("wrong rendition: %+v", sess.Qualities)
		}
	}
	room["isPw"] = true
	before := watches.Load()
	if call(t, c, "POST", "/api/v1/play", play, &reply) != 403 || !bytes.Contains(reply, []byte("panda_password_required")) || watches.Load() != before {
		t.Fatal("missing room password must not start a watch")
	}
	play.PandaPassword = "bad-password"
	if call(t, c, "POST", "/api/v1/play", play, &reply) != 403 || !bytes.Contains(reply, []byte("panda_password_rejected")) || bytes.Contains(reply, []byte("bad-password")) {
		t.Fatal("password error not sanitized")
	}
	play.PandaPassword = "0031"
	if call(t, c, "POST", "/api/v1/play", play, &sess) != 200 || !strings.Contains(sess.Danmaku.WSEndpoint, "playSession="+sess.SessionID) || strings.Contains(sess.Danmaku.WSEndpoint, "password") {
		t.Fatal("password-authorized playback needs scoped chat")
	}
	scope := c.sessionScope(sess.SessionID)
	if scope == nil || !scope.pandaChat.Matches("host") || scope.pandaChat.Matches("other") {
		t.Fatal("invalid chat binding")
	}
	room["type"], room["code"] = "fan", "broadcast-A"
	room["fanLevel"], room["liveType"] = 2, "rec"
	before = watches.Load()
	var detail json.RawMessage
	if call(t, c, "GET", "/api/v1/modes/live/detail?id=pandalive%3Ahost&extra=%7B%22pandaProfile%22%3Atrue%7D", nil, &detail) != 200 ||
		!bytes.Contains(detail, []byte(`"pandaProfile"`)) || !bytes.Contains(detail, []byte(`"days":30`)) || !bytes.Contains(detail, []byte(`"replay":true`)) || watches.Load() != before {
		t.Fatal("creator profile must show terms and replay status without starting a watch")
	}
	funds.Store(200)
	playWithOwner := func(owner string, out any) int {
		raw, _ := json.Marshal(play)
		r, _ := http.NewRequest("POST", c.Info().APIBaseURL+"/api/v1/play", bytes.NewReader(raw))
		r.Header.Set("Authorization", "Bearer "+c.Info().Token)
		r.Header.Set(pandaChatHeader, owner)
		res, e := http.DefaultClient.Do(r)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		if e = json.NewDecoder(res.Body).Decode(out); e != nil {
			t.Fatal(e)
		}
		return res.StatusCode
	}
	var envelope struct{ Error Error }
	if playWithOwner("web-a", &envelope) != 402 || envelope.Error.Admission == nil {
		t.Fatalf("missing quote: %v", envelope.Error)
	}
	q := envelope.Error.Admission
	if q.FanRule == nil || q.FanRule.Days != 30 || q.ReplayHint != "rec" {
		t.Fatal("missing admission terms or recording warning")
	}
	if q.Token == "" || q.Hearts != 130 || q.Balance == nil || *q.Balance != 200 || sponsors.Load() != 0 {
		t.Fatal("missing price, balance or automatic sponsorship")
	}
	play.PandaConfirm = q.Token
	if playWithOwner("", &reply) != 400 || playWithOwner("web-b", &reply) != 409 || sponsors.Load() != 0 {
		t.Fatal("confirmation accepted outside original gateway session")
	}
	var admitted PlaySession
	if playWithOwner("web-a", &admitted) != 200 || !admitted.IsLive || !strings.Contains(admitted.Danmaku.WSEndpoint, "playSession=") || sponsors.Load() != 1 {
		t.Fatal("failed to admit confirmed viewer")
	}
	if playWithOwner("web-a", &reply) != 409 || sponsors.Load() != 1 {
		t.Fatal("replay accepted")
	}
	play.PandaConfirm = ""
	if playWithOwner("web-a", &admitted) != 200 || sponsors.Load() != 1 {
		t.Fatal("already granted admission must be free")
	}
	room["type"] = "free"
	delete(room, "isPw")
	play.PandaPassword = ""
	if call(t, c, "DELETE", pandaAuthURL, nil, &st) != 200 || st.SignedIn {
		t.Fatal("failed to sign out")
	}
	// The active media lease must be revoked even if the browser left its
	// player tab open and never called /play/{sessionId} to release it.
	deadline := time.Now().Add(2 * time.Second)
	for {
		resp, err := http.Get(sess.StreamURL)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode == http.StatusNotFound {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("playback URL survived PandaLive logout")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("sealed login survived logout")
	}
	reset()
	if call(t, c, "GET", pandaAuthURL, nil, &st) != 200 || st.SignedIn {
		t.Fatal("logged-out account was restored")
	}
	if call(t, c, "POST", pandaAuthURL, login, &st) != 200 {
		t.Fatal("could not reauthorize")
	}
	reset()
	if err := os.WriteFile(keyPath, bytes.Repeat([]byte{43}, 32), 0600); err != nil {
		t.Fatal(err)
	}
	if call(t, c, "GET", pandaAuthURL, nil, &reply) != 502 {
		t.Fatal("accepted wrong encryption key")
	}
	if err := os.WriteFile(keyPath, key, 0600); err != nil {
		t.Fatal(err)
	}
	reset()
	stored, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	deny.Store(true)
	if call(t, c, "GET", pandaAuthURL, nil, &st) != 200 || st.SignedIn || st.Verified {
		t.Fatal("restored expired session")
	}
	kept := func(when string) {
		t.Helper()
		now, err := os.ReadFile(file)
		if err != nil || !bytes.Equal(now, stored) {
			t.Fatalf("%s: the saved login was removed or rewritten: %v", when, err)
		}
	}
	kept("expired at restore")
	// Asking for the account again retries the saved login: a guest answer may
	// have been the site's own trouble.
	deny.Store(false)
	if call(t, c, "GET", pandaAuthURL, nil, &st) != 200 || !st.SignedIn {
		t.Fatal("could not go on with the saved login")
	}
	guests.Store(1)
	if call(t, c, "GET", feed+"following_pandalive", nil, nil) != 200 {
		t.Fatal("one guest answer was not checked again")
	}
	kept("one guest answer")
	silent.Store(true)
	for _, url := range []string{feed + "following_pandalive", pandaAuthURL + "?balance=1"} {
		if call(t, c, "GET", url, nil, nil) != 502 {
			t.Fatalf("%s: an answer without a login state is a temporary failure", url)
		}
	}
	kept("answer without a login state")
	reset()
	if call(t, c, "GET", pandaAuthURL, nil, nil) != 502 {
		t.Fatal("restored from an answer without a login state")
	}
	kept("restart on an answer without a login state")
	silent.Store(false)
	if call(t, c, "GET", pandaAuthURL, nil, &st) != 200 || !st.SignedIn {
		t.Fatal("not restored once the site answered")
	}
	for _, url := range []string{feed + "following_pandalive", pandaAuthURL + "?balance=1"} {
		deny.Store(true)
		if call(t, c, "GET", url, nil, nil) != 401 {
			t.Fatalf("%s: ignored platform sign-out", url)
		}
		kept("signed out by the site")
		deny.Store(false)
		if call(t, c, "GET", pandaAuthURL, nil, &st) != 200 || !st.SignedIn {
			t.Fatal("could not go on with the saved login")
		}
	}
	if call(t, c, "DELETE", pandaAuthURL, nil, &st) != 200 || st.SignedIn {
		t.Fatal("failed to sign out")
	}
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("sealed login survived the user's sign-out")
	}
}

func TestLivePandaWebCredentials(t *testing.T) {
	t.Setenv("MYDOUYIN_WEB_PASSWORD", "")
	t.Setenv("MYDOUYIN_PANDA_KEY_FILE", filepath.Join(t.TempDir(), "test.key"))
	if login := newPandaWebLogin(t.TempDir()); login.file != "" {
		t.Fatal("enabled without a Web password")
	}
	t.Setenv("MYDOUYIN_WEB_PASSWORD", "test-only")
	t.Setenv("MYDOUYIN_PANDA_KEY_FILE", "")
	if login := newPandaWebLogin(t.TempDir()); login.file != "" {
		t.Fatal("enabled without a key")
	}
	for _, body := range []string{
		`{"cookie":"Cookie: broken"}`,
		`{"cookies":[{"domain":"api.pandalive.co.kr.invalid","name":"sessKey","value":"demo"}]}`,
		`{"cookies":[{"domain":"api.pandalive.co.kr","name":"sessKey","value":"demo","expirationDate":1}]}`,
	} {
		if _, err := parsePandaCookies([]byte(body)); err == nil {
			t.Error("accepted invalid or foreign cookie")
		}
	}
	cs, err := parsePandaCookies([]byte(`{"cookie":"[{\"domain\":\"api.pandalive.co.kr\",\"name\":\"sessKey\",\"value\":\"demo\",\"expires\":4102444800}]"}`))
	if err != nil || len(cs) != 1 || !cs[0].Expires.Equal(time.Unix(4102444800, 0)) {
		t.Fatal("could not preserve cookie expiry")
	}
}
