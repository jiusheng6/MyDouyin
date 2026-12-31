package dy

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"

	"douyin/internal/sign"
)

// scriptedPage runs the scripts it is given in node, in a page that signs its
// reads only a while after it is complete, as Douyin's does.
type scriptedPage struct {
	fakeWeb
	node, setup string
}

func (p *scriptedPage) Eval(ctx context.Context, js string) ([]byte, error) {
	return exec.CommandContext(ctx, p.node, "-e", `
let sdk = false, asks = 0;
const items = {};
const localStorage = {getItem: (k) => items[k] ?? null}, window = {bdms: {}};
const document = {readyState: "complete", getElementById: () => null, querySelector: () => null, querySelectorAll: () => []};
setTimeout(() => { window.DTraitSDK = {}; sdk = true; }, 300);
const signKeys = () => { items["security-sdk/s_sdk_sign_data_key/web_protect"] = JSON.stringify({data: JSON.stringify({ticket: "t"})}); };
const answered = '{"status_code":0,"comments":[{"cid":"r1","text":"楼中楼"}],"cursor":1,"has_more":0}';
`+p.setup+`
const fetch = async (u, o) => ({status: 200, headers: {get: () => ""}, text: async () => answer(o) ? answered : ""});
(async () => {`+js+`})().then(v => { console.log(JSON.stringify(v ?? null)); process.exit(0); }, e => { console.error(e); process.exit(1); });`).Output()
}

// #1762: from 0.4.21 a read sent before the page signed, answered empty, passed
// for a login without keys, and the button by the replies then took the login
// out of the phone.
func TestRepliesWaitForThePageToSign1762(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is needed to execute the WebView script")
	}
	for _, tc := range []struct {
		name, cookie, setup string
		guard, ok, unsigned bool
	}{
		{name: "a login made here", cookie: "sessionid=s", setup: `signKeys(); const answer = () => sdk;`, ok: true},
		{name: "keys that come with the page's scripts", cookie: "sessionid=s", setup: `setTimeout(signKeys, 250); const answer = () => sdk;`, ok: true},
		{name: "no keys at all", cookie: "sessionid=s", setup: `const answer = () => false;`, unsigned: true},
		{name: "signed with the computer's keys, held back", cookie: "sessionid=s", setup: `const answer = () => false;`, guard: true},
		{name: "a visitor, not kept waiting", cookie: "ttwid=v", setup: `const answer = () => !sdk;`, ok: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			if tc.guard {
				testGuard(t)
			}
			c := &Client{signer: sign.New(ua)}
			c.login.Store(&login{cookie: tc.cookie})
			c.SetWeb(&scriptedPage{node: node, setup: tc.setup})
			c.KeepReplyPage()
			rs, err := c.Replies("v1", "c1")()
			if tc.ok {
				if err != nil || len(rs) != 1 || rs[0].Text != "楼中楼" {
					t.Fatalf("replies %v, %v", rs, err)
				}
				return
			}
			held, ok := errors.AsType[*VerifyError](err)
			if !ok || held.Unsigned != tc.unsigned || (len(held.Headers) > 0) != tc.guard {
				t.Fatalf("held back as %#v, want unsigned %v", err, tc.unsigned)
			}
			if tc.guard && !strings.Contains(held.Headers["Bd-Ticket-Guard-Version"], "2") {
				t.Fatalf("the verification's read goes unsigned: %v", held.Headers)
			}
		})
	}
}
