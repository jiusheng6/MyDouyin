package dy

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"douyin/internal/sign"
)

// A login synced from a computer, now disconnected: the phone has its cookies
// and the material the computer's page gave, and its own page has no keys.
// Held back, the read goes to that page signed, and so does the verification.
func TestRepliesOnAPageWithoutKeysGoSigned1520(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	testGuard(t)
	c := &Client{
		http: &http.Client{Transport: funcRT(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Status: "200 OK", Header: http.Header{"X-Vc-Bdturing-Parameters": {"eyJ0eXBlIjoidmVyaWZ5In0="}},
				Body: io.NopCloser(strings.NewReader(""))}, nil
		})},
		signer: sign.New(ua),
	}
	c.login.Store(&login{cookie: "sessionid=s"})
	w := &fakeWeb{replies: []string{
		`{"http":200,"text":"","verify":true}`,
		reply(`{"status_code":0,"comments":[{"cid":"r1","text":"楼中楼"}],"cursor":1,"has_more":0}`),
	}}
	c.SetWeb(w)

	_, err := c.Replies("v1", "c1")()
	held, ok := errors.AsType[*VerifyError](err)
	if !ok || held.Headers["Bd-Ticket-Guard-Client-Data"] == "" {
		t.Fatalf("held back as %#v, want the verification's read signed", err)
	}
	c.KeepReplyPage() // the verification was passed
	rs, err := c.Replies("v1", "c1")()
	if err != nil || len(rs) != 1 || rs[0].Text != "楼中楼" {
		t.Fatalf("after the verification: %v %v", rs, err)
	}
	for i, js := range w.scripts {
		if !strings.Contains(js, `"Bd-Ticket-Guard-Client-Data":"`) || !strings.Contains(js, "headers: guardHeaders") {
			t.Errorf("page read %d goes unsigned", i)
		}
	}
	if h := c.pageGuard(videoDetailPath); h != nil {
		t.Errorf("another read signed too: %v", h)
	}
}

// #1704: the same login without the computer's keys. Its reads go unsigned and
// are answered empty, for which the page would bring up no captcha to pass; a
// visitor's are held back for a real one.
func TestRepliesUnsignedByThisDeviceWantALoginHere1704(t *testing.T) {
	for _, tc := range []struct {
		name, cookie, page string
		unsigned           bool
	}{
		{"synced login", "sessionid=s", `{"http":200,"text":"","unsigned":true}`, true},
		{"synced login, captcha", "sessionid=s", `{"http":200,"text":"","verify":true}`, false},
		{"login made here", "sessionid=s", `{"http":200,"text":"","unsigned":false}`, false},
		{"visitor", "ttwid=v", `{"http":200,"text":"","unsigned":true}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &Client{configDir: t.TempDir(), signer: sign.New(ua)}
			c.login.Store(&login{cookie: tc.cookie})
			c.SetWeb(&fakeWeb{replies: []string{"null", tc.page}}) // RefreshGuard finds no keys, then the read
			_, err := c.Replies("v1", "c1")()
			held, ok := errors.AsType[*VerifyError](err)
			if !ok || !errors.Is(err, ErrVerify) || held.Unsigned != tc.unsigned {
				t.Fatalf("held back as %#v, want unsigned %v", err, tc.unsigned)
			}
		})
	}
}
