package tiktok

import (
	"errors"
	"net/http"
	"os/exec"
	"strings"
	"testing"

	"douyin/internal/dy"
)

func TestBrowserReplyClassification(t *testing.T) {
	for _, tc := range []struct {
		name, raw string
		want      error
	}{
		{"blank", `{"status":200,"text":"  "}`, ErrEmptyResponse},
		{"null result", `{"status":200,"text":"null"}`, ErrEmptyResponse},
		{"empty object", `{"status":200,"text":"{ }"}`, ErrEmptyResponse},
		{"verification header", `{"status":403,"challenge":true}`, ErrVerify},
		{"verification code", `{"status":200,"text":"{\"statusCode\":10000}"}`, ErrVerify},
		{"verification event", `{"status":200,"text":"{\"verify_event\":\"private\"}"}`, ErrVerify},
		{"ordinary site scripts", `{"status":200,"text":"<title>private</title><script src='sec_sdk/captcha.js'></script>"}`, ErrHTMLResponse},
		{"script id", `{"status":200,"text":"<script id='captcha-sdk'></script>"}`, ErrHTMLResponse},
		{"challenge page", `{"status":200,"text":"<div id='captcha-container'></div>"}`, ErrVerify},
		{"empty list", `{"status":200,"text":"{\"userList\":[]}"}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &Client{}
			c.SetWeb(&stubWeb{reply: func(string) ([]byte, error) { return []byte(tc.raw), nil }})
			_, err := c.Following()()
			if !errors.Is(err, tc.want) || err != nil && strings.Contains(err.Error(), "private") {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}

func TestBrowserReplyOnlyObservesCurrentResponse(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs Node for offline browser script tests")
	}
	for _, tc := range []struct {
		name, method, suffix string
		challenge, seen      bool
	}{
		{"no markers", "GET", "", false, false},
		{"response marker", "GET", "&X-Bogus=private", false, true},
		{"empty parameter", "GET", "&X-Gnarly=", false, false},
		{"verification", "GET", "&X-Gnarly=private", true, true},
		{"unconfirmed write", "POST", "", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &Client{webStore: &WebCookieStore{}}
			w := &stubWeb{reply: func(js string) ([]byte, error) {
				// Run only the generated page script. All input and network responses are synthetic.
				const harness = `
const [suffix, challenge] = process.argv.slice(2);
const location = {origin:"https://www.tiktok.com"};
const document = {cookie:"",getElementById:()=>null}, history = {}, screen = {};
const navigator = {platform:"Linux x86_64", language:"en-US", userAgentData:{platform:"Linux"}};
const performance = {getEntriesByType:()=>[{name:"https://www.tiktok.com/api/user/list/?X-Bogus=stale"}]};
let calls = 0;
const fetch = async url => {
  calls++;
  const q = new URL(url).searchParams;
  if (q.get("os") !== "linux" || q.get("browser_platform") !== "Linux x86_64") throw Error();
  return {status:200, url:url+suffix, text:async()=>"", headers:{
    get:key=>challenge === "yes" && key === "x-tt-verify" ? "private" : null
  }};
};
(async()=>{`
				cmd := exec.CommandContext(t.Context(), node, "-", tc.suffix, map[bool]string{true: "yes", false: "no"}[tc.challenge])
				cmd.Stdin = strings.NewReader(harness + js + `
})().then(reply=>{
  if(calls!==1 || JSON.stringify(reply).includes("private")) throw Error("unexpected retry or disclosure");
  console.log(JSON.stringify(reply))
})`)
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("page script failed: %v %s", err, out)
				}
				return out, nil
			}}
			c.SetWeb(w)
			_, err := c.call(tc.method, "/api/user/list/", "scene=21", "")
			var r *BrowserReplyError
			if !errors.As(err, &r) || r.Status != http.StatusOK || r.SignatureSeen != tc.seen ||
				errors.Is(err, ErrVerify) != tc.challenge || errors.Is(err, ErrEmptyResponse) == tc.challenge {
				t.Fatalf("unexpected response classification: %+v", err)
			}
		})
	}
}

func TestScopedCookiesRemainBrowserOnly(t *testing.T) {
	l := loginFromCookies([]dy.Cookie{{Name: "sessionid", Value: "root", Path: "/"},
		{Name: "sessionid", Value: "scoped", Path: "/api/"}, {Name: "tt_csrf_token", Value: "scoped", Path: "/api/"}})
	if l.sessionID != "root" || l.csrfToken != "" || strings.Contains(l.cookie+l.mediaCookie, "scoped") {
		t.Fatal("a path-scoped value leaked into flattened headers")
	}
}
