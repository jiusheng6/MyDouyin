package pandalive

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/live"
)

type testRoom struct {
	p                         *Provider
	kind, cast, price, reason string
	funds                     int64
	pw, timeout               bool
	title                     string
	days                      int
	authorized                atomic.Bool
	sponsors                  atomic.Int32
}

func admissionFixture(t *testing.T, kind string) *testRoom {
	f := &testRoom{kind: kind, cast: "cast-1", price: "130", reason: "needCoin", funds: 200, days: 30}
	if kind == "fan" {
		f.reason = "needFan"
	}
	f.p = NewProvider(&http.Client{Transport: transport(func(r *http.Request) *http.Response {
		media := strings.Replace(liveMedia, `"type":"free"`, fmt.Sprintf(`"type":%q,"code":%q,"isPw":%v`, f.kind, f.cast, f.pw), 1)
		if f.title != "" {
			media = strings.Replace(media, "음악", f.title, 1)
		}
		switch r.URL.Path {
		case "/live.m3u8":
			return reply("#EXTM3U\n#EXTINF:2,\nsegment.ts\n")
		case "/v1/member/login_info":
			return reply(strings.Replace(signedIn, `"isLogin"`, fmt.Sprintf(`"coinHave":%d,"isLogin"`, f.funds), 1))
		case "/v1/live/bj_list":
			return reply(strings.Replace(profiles, liveMedia, media, 1))
		case "/v1/member/bj":
			media = strings.Replace(media, `"type":"fan"`, `"type":"fan","fanLevel":2`, 1)
			return reply(fmt.Sprintf(`{"result":true,"bjInfo":{"idx":"42","id":"host"},"media":%s,"fanGrade":[{"level":1,"coin":10,"expDay":60},{"level":2,"coin":130,"expDay":%d}]}`, media, f.days))
		case "/v1/live/play":
			if r.FormValue("userId") != "42" {
				t.Error("wrong channel")
			}
			if f.pw && r.FormValue("password") != "1234" {
				t.Error("lost room password")
			}
			switch r.FormValue("action") {
			case "watch":
				if r.Form.Has("heart") {
					t.Error("watch must not spend")
				}
				if !f.authorized.Load() {
					res := reply(fmt.Sprintf(`{"result":false,"errorData":{"code":%q,"info":{"needCoin":%s}}}`, f.reason, f.price))
					res.StatusCode = 400
					return res
				}
				body := strings.Replace(playing, liveMedia, media, 1)
				return reply(strings.Replace(body, `"result":true`, `"result":true,"playMode":"play"`, 1))
			case "spon":
				if r.FormValue("heart") != f.price {
					t.Error("wrong charge")
				}
				f.sponsors.Add(1)
				if f.timeout {
					return reply("incomplete")
				}
				f.authorized.Store(true)
				return reply(`{"result":true}`)
			}
		}
		t.Errorf("unexpected request %s", r.URL.Path)
		return reply("{}")
	})})
	if _, err := f.p.SignIn(t.Context(), testCookies()); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *testRoom) resolve(ctx context.Context, owner, token string) error {
	if f.pw {
		ctx = WithRoomPassword(ctx, "host", "1234")
	}
	_, err := f.p.ResolveStream(WithAdmission(ctx, owner, token), live.StreamRequest{RoomID: "host"})
	return err
}
func (f *testRoom) quote(t *testing.T) *Admission {
	t.Helper()
	err := f.resolve(t.Context(), "viewer", "")
	var q *Admission
	if !errors.As(err, &q) || !q.ValidFor("host") || q.Balance == nil || *q.Balance != f.funds || string(q.Kind) != f.kind {
		t.Fatalf("bad quote: %+v %v", q, err)
	}
	return q
}

func TestPandaFanRuleUsesCurrentLevelAndRechecks(t *testing.T) {
	f := admissionFixture(t, "fan")
	profile, err := f.p.Profile(t.Context(), "host")
	want := FanRule{Level: 2, Hearts: 130, Days: 30}
	if err != nil || profile.FanRule == nil || *profile.FanRule != want {
		t.Fatal("wrong grade for this broadcast", err)
	}
	f.price = "120"
	q := f.quote(t)
	if q.FanRule == nil || *q.FanRule != want || q.Hearts != 120 || q.Token == "" {
		t.Fatal("the grade threshold must not replace the actual price")
	}
	f.days = 60
	if err := f.resolve(t.Context(), "viewer", q.Token); !errors.Is(err, ErrAdmissionChanged) || f.sponsors.Load() != 0 {
		t.Fatal("grade period changed during checkout")
	}
	f.days = 0
	if q := f.quote(t); q.FanRule != nil {
		t.Fatal("must not guess a missing validity period")
	}
}

func TestPandaAdmissionReplayHint(t *testing.T) {
	if targetFor(live.RoomStatus{Title: "Music", PandaReplay: true}).replayHint != "rec" {
		t.Fatal("the platform can identify a recording even without an explicit title marker")
	}
	for title, want := range map[string]string{
		"[녹] 19) 음악": "녹", "음악 ( 녹방 )": "녹방", "오늘 녹화 방송!": "녹화 방송",
		"【재방】다시": "재방", "［녹］다시": "녹", "LIVE • replay": "replay",
		"재방문 감사합니다": "", "녹음 중": "", "생방송": "", "녹차": "", "녹방아님": "",
	} {
		if got := ReplayHint(title); got != want {
			t.Errorf("%q: got %q, want %q", title, got, want)
		}
	}
	f := admissionFixture(t, "fan")
	q := f.quote(t)
	f.title = "[녹] 음악"
	if err := f.resolve(t.Context(), "viewer", q.Token); !errors.Is(err, ErrAdmissionChanged) || f.sponsors.Load() != 0 {
		t.Fatal("a replay marker added during checkout must invalidate the old confirmation")
	}
	if q = f.quote(t); q.ReplayHint != "녹" || q.Token == "" {
		t.Fatal("missing replay hint or confirmation")
	}
	if err := f.resolve(t.Context(), "viewer", q.Token); err != nil || f.sponsors.Load() != 1 {
		t.Fatal("explicit confirmation should still work")
	}
}

func TestPandaAdmissionConsent(t *testing.T) {
	for _, kind := range []string{"charge", "fan"} {
		t.Run(kind, func(t *testing.T) {
			f := admissionFixture(t, kind)
			f.pw = true
			q := f.quote(t)
			if q.Hearts != 130 || q.Token == "" || f.sponsors.Load() != 0 {
				t.Fatal("wrong price or automatic charge")
			}
			if !errors.Is(f.resolve(t.Context(), "other", q.Token), ErrAdmissionChanged) {
				t.Fatal("wrong device")
			}
			if err := f.resolve(t.Context(), "viewer", q.Token); err != nil {
				t.Fatal(err)
			}
			if !errors.Is(f.resolve(t.Context(), "viewer", q.Token), ErrAdmissionChanged) {
				t.Fatal("ticket replay")
			}
			if err := f.resolve(t.Context(), "viewer", ""); err != nil {
				t.Fatal("reopen", err)
			}
			if f.sponsors.Load() != 1 {
				t.Fatal("duplicate payment")
			}
		})
	}
}

func TestPandaAdmissionRechecks(t *testing.T) {
	for _, test := range []string{"granted", "price", "broadcast", "expired", "account", "balance", "invalid", "purchase", "missing-cast"} {
		t.Run(test, func(t *testing.T) {
			f := admissionFixture(t, "fan")
			q := f.quote(t)
			switch test {
			case "granted":
				f.authorized.Store(true)
			case "price":
				f.price = "131"
			case "broadcast":
				f.cast = "cast-2"
			case "expired":
				ticket := f.p.tickets[q.Token]
				ticket.expires = time.Now().Add(-time.Second)
				f.p.tickets[q.Token] = ticket
			case "account":
				f.p.SignOut()
				if _, err := f.p.SignIn(t.Context(), testCookies()); err != nil {
					t.Fatal(err)
				}
			case "balance":
				f.funds = 0
			case "invalid":
				f.price = "null"
			case "purchase":
				f.reason = "needCoinPurchase"
			case "missing-cast":
				f.cast = ""
			}
			err := f.resolve(t.Context(), "viewer", q.Token)
			if f.sponsors.Load() != 0 || (err == nil) != (test == "granted") {
				t.Fatalf("unexpected action, err=%v", err)
			}
			var quote *Admission
			if test == "price" && (!errors.As(err, &quote) || quote.Hearts != 131 || quote.Token == "" || quote.Token == q.Token) {
				t.Fatal("price change needs fresh confirmation")
			}
			if (test == "balance" || test == "purchase") && (!errors.As(err, &quote) || quote.Token != "") {
				t.Fatal("must disable payment")
			}
		})
	}
}

func TestPandaAdmissionConcurrentLostReply(t *testing.T) {
	f := admissionFixture(t, "charge")
	f.timeout = true
	one, two := f.quote(t), f.quote(t)
	var wg sync.WaitGroup
	for _, q := range []*Admission{one, two, one, two} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := f.resolve(t.Context(), "viewer", q.Token)
			if !errors.Is(err, ErrAdmissionChanged) && !errors.Is(err, ErrAdmissionPending) {
				t.Errorf("unexpected result %v", err)
			}
		}()
	}
	wg.Wait()
	if err := f.resolve(t.Context(), "viewer", ""); !errors.Is(err, ErrAdmissionPending) {
		t.Fatalf("lost reply: %v", err)
	}
	if f.sponsors.Load() != 1 {
		t.Fatalf("charged %d times", f.sponsors.Load())
	}
}
