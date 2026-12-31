package sdk

import (
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/margbug01/opendy/sdk/model"
)

func sampleTGMaterial() *TicketGuardMaterial {
	return &TicketGuardMaterial{
		HMACKeyBase64: "AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA=",
		Ticket:        "ticket-abc",
		TSSignRee:     "ts.1.reeproof",
		StaticHeaders: map[string]string{
			"bd-ticket-guard-version":     "3",
			"token-tlb-tag":               "sttt|10|tag",
			"X-Tt-Token":                  "should-not-override-session-token",
			"Cookie":                      "should-not-override-cookie",
			"bd-ticket-guard-client-data": "should-be-replaced",
		},
	}
}

func TestTicketGuardClientDataGoldenVector(t *testing.T) {
	m := sampleTGMaterial()
	got, err := m.ClientData("/aweme/v1/comment/publish/", time.Unix(1700000000, 0))
	if err != nil {
		t.Fatal(err)
	}
	want := "eyJyZXFfY29udGVudCI6InRpY2tldCxwYXRoLHRpbWVzdGFtcCIsInRpbWVzdGFtcCI6MTcwMDAwMDAwMCwidHNfc2lnbiI6IiIsInRzX3NpZ25fcmVlIjoidHMuMS5yZWVwcm9vZiIsInJlcV9zaWduIjoiIiwicmVxX3NpZ25fcmVlIjoiRGE0bE9udjRJR0tndWtUYU42cWxwYU5vU2RyL2JYbjk5VHFhM2ExWCtraz0ifQ=="
	if got != want {
		t.Fatalf("ClientData mismatch:\n got: %s\nwant: %s", got, want)
	}

	hdrs, err := m.Headers("/aweme/v1/comment/delete/", time.Unix(1700000001, 0))
	if err != nil {
		t.Fatal(err)
	}
	if hdrs["token-tlb-tag"] != "sttt|10|tag" || hdrs["bd-ticket-guard-version"] != "3" {
		t.Fatalf("static headers not kept: %v", hdrs)
	}
	if _, ok := hdrs["X-Tt-Token"]; ok {
		t.Fatal("X-Tt-Token must come from session, not static headers")
	}
	if _, ok := hdrs["Cookie"]; ok {
		t.Fatal("Cookie must not be in TicketGuard headers")
	}
}

func TestPublishAndDeleteCommentAppSingleAttempt(t *testing.T) {
	c, tr := newTestSDKClient(t, func(r *Request) (*Response, error) {
		if strings.Contains(r.URL, "/publish/") {
			return jsonResponse(`{"status_code":0,"status_msg":"评论成功","comment":{"cid":"7724760000000000001","text":"hello"}}`), nil
		}
		return jsonResponse(`{"status_code":0,"msg":"success"}`), nil
	})
	if err := c.SetSession(model.Session{
		Cookies:    map[string]string{"sessionid": "sess1"},
		XTtToken:   "xtt-123",
		DeviceID:   "9999999999999999",
		InstallID:  "8888888888888888",
		DeviceType: "sdk_gphone64_arm64",
		UserAgent:  "app-ua",
	}); err != nil {
		t.Fatal(err)
	}
	c.SetTicketGuard(sampleTGMaterial())

	cid, err := c.PublishCommentApp(context.Background(), AppCommentReq{AwemeID: "aw1", Text: "  hello  "})
	if err != nil {
		t.Fatal(err)
	}
	if cid != "7724760000000000001" {
		t.Fatalf("cid = %q", cid)
	}
	if len(tr.calls) != 1 {
		t.Fatalf("publish must call transport exactly once, got %d", len(tr.calls))
	}
	req := tr.calls[0]
	u, _ := url.Parse(req.URL)
	if u.Path != "/aweme/v1/comment/publish/" || u.Query().Get("device_id") != "9999999999999999" || u.Query().Get("enter_from") != "video_detail" {
		t.Fatalf("unexpected URL: %s", u)
	}
	vals, _ := url.ParseQuery(string(req.Body))
	if vals.Get("text") != "hello" || vals.Get("aweme_id") != "aw1" || vals.Get("channel_id") != "0" || vals.Get("reply_id") != "0" {
		t.Fatalf("unexpected form: %v", vals)
	}
	sum := md5.Sum(req.Body)
	if req.Headers["X-SS-STUB"] != strings.ToUpper(hex.EncodeToString(sum[:])) {
		t.Fatalf("X-SS-STUB mismatch")
	}
	if req.Headers["Cookie"] == "should-not-override-cookie" || req.Headers["X-Tt-Token"] != "xtt-123" {
		t.Fatalf("session token/cookie must win over static headers")
	}
	cdB64 := req.Headers["bd-ticket-guard-client-data"]
	if cdB64 == "" || cdB64 == "should-be-replaced" {
		t.Fatalf("missing computed client-data header")
	}
	// Verify CD signature matches material at the embedded timestamp
	var cdObj struct {
		Timestamp int64 `json:"timestamp"`
	}
	cdRaw, _ := base64.StdEncoding.DecodeString(cdB64)
	_ = json.Unmarshal(cdRaw, &cdObj)
	expectedCD, err := sampleTGMaterial().ClientData("/aweme/v1/comment/publish/", time.Unix(cdObj.Timestamp, 0))
	if err != nil || cdB64 != expectedCD {
		t.Fatalf("client-data HMAC not valid for embedded timestamp: err=%v", err)
	}

	if err := c.DeleteCommentApp(context.Background(), cid); err != nil {
		t.Fatal(err)
	}
	if len(tr.calls) != 2 {
		t.Fatalf("expected 2 total calls, got %d", len(tr.calls))
	}
	dvals, _ := url.ParseQuery(string(tr.calls[1].Body))
	if dvals.Get("cid") != cid || dvals.Get("action") != "1" {
		t.Fatalf("delete form mismatch: %v", dvals)
	}
}

func TestPublishCommentAppNeverRetriesOnErrorStatus(t *testing.T) {
	c, tr := newTestSDKClient(t, func(r *Request) (*Response, error) {
		return jsonResponse(`{"status_code":8,"status_msg":"用户未登录"}`), nil
	})
	c.SetTicketGuard(sampleTGMaterial())
	if _, err := c.PublishCommentApp(context.Background(), AppCommentReq{AwemeID: "aw1", Text: "hi"}); err == nil {
		t.Fatal("expected error for status_code=8")
	}
	if len(tr.calls) != 1 {
		t.Fatalf("must never retry publish, got %d calls", len(tr.calls))
	}
}

func TestSendDirectMessageAppWireAndReceipt(t *testing.T) {
	c, tr := newTestSDKClient(t, func(r *Request) (*Response, error) {
		// Build real-format protobuf envelope reply: field 3=0, field 4="OK", field 6={100:{1:serverID, 3:0}}
		ack := imPb(nil).uint(1, 7724762149993875003).uint(3, 0)
		wrap := imPb(nil).bytes(100, ack)
		resp := imPb(nil).uint(3, 0).str(4, "OK").bytes(6, wrap)
		return jsonResponse(string(resp)), nil
	})
	if err := c.SetSession(model.Session{
		Cookies:    map[string]string{"sessionid": "sess1"},
		XTtToken:   "xtt-app-token",
		DeviceID:   "9999999999999999",
		DeviceType: "sdk_gphone64_arm64",
		UserAgent:  "app-ua",
	}); err != nil {
		t.Fatal(err)
	}

	conv := IMConversation{ID: "0:1:111:222", ShortID: 7475576930293580298, Ticket: "conv-ticket-1"}
	got, err := c.SendDirectMessageApp(context.Background(), conv, " 你好 ")
	if err != nil {
		t.Fatal(err)
	}
	if got.ServerID != 7724762149993875003 {
		t.Fatalf("ServerID = %d", got.ServerID)
	}
	if len(tr.calls) != 1 {
		t.Fatalf("expected exactly 1 send attempt, got %d", len(tr.calls))
	}
	req := tr.calls[0]
	if req.Method != http.MethodPost || !strings.HasSuffix(req.URL, "/v1/message/send") {
		t.Fatalf("unexpected request URL: %s", req.URL)
	}
	if req.Headers["X-Tt-Token"] != "xtt-app-token" || req.Headers["Content-Type"] != "application/x-protobuf" {
		t.Fatalf("missing IM HTTP headers: %v", req.Headers)
	}

	// Decode envelope and verify App-native fields
	fields := mustIMFields(t, req.Body)
	getStr := func(n int) string {
		for _, f := range fields {
			if f.n == n && f.wt == 2 {
				return string(f.raw)
			}
		}
		return ""
	}
	getUint := func(n int) uint64 {
		for _, f := range fields {
			if f.n == n && f.wt == 0 {
				return f.v
			}
		}
		return 0
	}
	if getUint(1) != 100 || getStr(4) != "xtt-app-token" || getUint(18) != 4 || getStr(21) != "douyin" || getStr(22) != "douyin_main" {
		t.Fatalf("IM envelope fields mismatch: cmd=%d auth=%d biz=%q access=%q", getUint(1), getUint(18), getStr(21), getStr(22))
	}
}

func TestSendDirectMessageAppRejectsWithoutRetry(t *testing.T) {
	c, tr := newTestSDKClient(t, func(r *Request) (*Response, error) {
		ack := imPb(nil).uint(3, 3)
		resp := imPb(nil).uint(3, 0).str(4, "OK").bytes(6, imPb(nil).bytes(100, ack))
		return jsonResponse(string(resp)), nil
	})
	_ = c.SetSession(model.Session{XTtToken: "xtt", Cookies: map[string]string{"sessionid": "s"}})
	_, err := c.SendDirectMessageApp(context.Background(), IMConversation{ID: "0:1:1:2", ShortID: 99}, "hi")
	if err == nil {
		t.Fatal("expected send rejection error")
	}
	if len(tr.calls) != 1 {
		t.Fatalf("send must never retry, got %d calls", len(tr.calls))
	}
}

func TestFetchIMConversationsParsing(t *testing.T) {
	// Build one conversation record: outer {1: {1: convID, 2: shortID, 4: ticket, 9: inbox, 6: {1: {1: uid, 5: secUID}}}}
	who := imPb(nil).uint(1, 12345).str(5, "sec-uid-A")
	participant := imPb(nil).bytes(1, who)
	info := imPb(nil).str(1, "0:1:11:22").uint(2, 555).str(4, "tk").uint(9, 1).bytes(6, participant)
	item := imPb(nil).bytes(1, info)
	bodyMsg := imPb(nil).bytes(1, item).uint(2, 1).uint(3, 777)
	innerWrap := imPb(nil).bytes(imCmdInboxInit, bodyMsg)
	resp := imPb(nil).uint(3, 0).bytes(6, innerWrap)

	c, _ := newTestSDKClient(t, func(r *Request) (*Response, error) {
		return jsonResponse(string(resp)), nil
	})
	chats, next, more, err := c.FetchIMConversations(context.Background(), 0)
	if err != nil || !more || next != 777 || len(chats) != 1 {
		t.Fatalf("unexpected inbox parse result: chats=%d next=%d more=%v err=%v", len(chats), next, more, err)
	}
	if chats[0].ID != "0:1:11:22" || chats[0].ShortID != 555 || chats[0].Ticket != "tk" || len(chats[0].ParticipantSecUIDs) != 1 || chats[0].ParticipantSecUIDs[0] != "sec-uid-A" {
		t.Fatalf("conversation fields mismatch: %+v", chats[0])
	}
}

func mustIMFields(t *testing.T, b []byte) []imField {
	t.Helper()
	fs, err := imDecodeFields(b)
	if err != nil {
		t.Fatal(err)
	}
	return fs
}

func TestPublishCommentAppKeepsEveryCidDigit(t *testing.T) {
	for _, body := range []string{
		`{"status_code":0,"comment":{"cid":"7724760000000000001"}}`,
		`{"status_code":0,"comment":{"cid":7724760000000000001}}`,
		`{"status_code":0,"comment":null,"cid":7724760000000000001}`,
	} {
		c, tr := newTestSDKClient(t, func(*Request) (*Response, error) { return jsonResponse(body), nil })
		c.SetTicketGuard(sampleTGMaterial())
		cid, err := c.PublishCommentApp(context.Background(), AppCommentReq{AwemeID: "1", Text: "x", ReplyID: "22", ReplyToReplyID: "33"})
		if err != nil || cid != "7724760000000000001" {
			t.Errorf("%s: cid=%q err=%v", body, cid, err)
		}
		if form, _ := url.ParseQuery(string(tr.calls[0].Body)); form.Get("reply_id") != "22" || form.Get("reply_to_reply_id") != "33" {
			t.Errorf("reply form = %v", form)
		}
	}
}

// A write whose outcome is unknown is sent once, and Retryable does not invite
// the caller to send it again.
func TestWritesSentOnceWhenOutcomeUnknown(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name        string
		resp        *Response
		unconfirmed bool
	}{
		{"connection lost", nil, true},
		{"HTTP 502", &Response{StatusCode: 502}, true},
		{"empty answer", &Response{StatusCode: 200}, true},
		{"unreadable answer", jsonResponse("<html>"), true},
		{"redirect", &Response{StatusCode: 307}, false},
		{"HTTP 429", &Response{StatusCode: 429}, false},
	} {
		c, tr := newTestSDKClient(t, func(*Request) (*Response, error) {
			if tc.resp == nil {
				return nil, errors.New("reset")
			}
			return tc.resp, nil
		})
		c.retryAttempts = 3
		_ = c.SetSession(model.Session{XTtToken: "tok"})
		c.SetTicketGuard(sampleTGMaterial())
		for name, write := range map[string]func() error{
			"publish": func() error {
				_, err := c.PublishCommentApp(ctx, AppCommentReq{AwemeID: "1", Text: "x"})
				return err
			},
			"delete": func() error { return c.DeleteCommentApp(ctx, "1") },
			"dm": func() error {
				_, err := c.SendDirectMessageApp(ctx, IMConversation{ID: "a", ShortID: 1}, "x")
				return err
			},
		} {
			tr.calls = nil
			err := write()
			if err == nil || len(tr.calls) != 1 || !tr.calls[0].NoRedirect {
				t.Errorf("%s, %s: calls=%d err=%v", tc.name, name, len(tr.calls), err)
			}
			if errors.Is(err, ErrWriteUnconfirmed) != tc.unconfirmed || tc.unconfirmed && Retryable(err) {
				t.Errorf("%s, %s: unconfirmed want %v, retryable=%v: %v", tc.name, name, tc.unconfirmed, Retryable(err), err)
			}
		}
	}
}

func TestTicketGuardStaticHeadersNeverReplaceRequestHeaders(t *testing.T) {
	m := sampleTGMaterial()
	m.StaticHeaders = map[string]string{
		"x-gorgon": "stale", "X-Argus": "stale", "user-agent": "stale", "accept-encoding": "br", "COOKIE": "stale", "x-tt-token": "stale",
		"sdk-version": "2",
	}
	h, err := m.Headers("/x/", time.Unix(1, 0))
	if err != nil || len(h) != 2 || h["sdk-version"] != "2" || h["bd-ticket-guard-client-data"] == "" {
		t.Fatalf("headers = %v, err = %v", h, err)
	}
}

func TestSendDirectMessageAppReceipts(t *testing.T) {
	ack := func(id, state uint64, check string) []byte {
		a := imPb(nil).uint(1, id).uint(3, state).str(6, check)
		return imPb(nil).uint(3, 0).str(4, "OK").bytes(6, imPb(nil).bytes(imCmdSendMessage, a))
	}
	for _, tc := range []struct {
		name string
		raw  []byte
		want error  // nil and no text: sent
		text string // in the error
	}{
		{name: "sent", raw: ack(123, 0, "")},
		{name: "sent, check passed", raw: ack(123, 0, `{"status_code":0,"raw_check_code":0}`)},
		{name: "sent with notice 8101", raw: ack(123, 0, `{"status_code":8101}`)},
		{name: "self visible by check", raw: ack(123, 0, `{"status_code":0,"raw_check_code":1}`), want: ErrMessageSelfVisible},
		{name: "self visible by state", raw: ack(123, 4, ""), want: ErrMessageSelfVisible},
		{name: "8611 with ID", raw: ack(123, 0, `{"status_code":8611,"raw_check_code":2}`), text: "8611"},
		{name: "8610 with ID", raw: ack(123, 0, `{"status_code":8610,"raw_check_code":2}`), text: "8610"},
		{name: "blocked with ID", raw: ack(123, 0, `{"status_code":9,"status_msg":"blocked"}`), text: "blocked"},
		{name: "plain text check", raw: ack(123, 0, "发送频率过快"), text: "发送频率过快"},
		{name: "templated tip", raw: ack(0, 3, `{"status_code":8610,"status_msg":{"msg_content":{"tips":"请前往{{1}}验证","template":[{"key":1,"name":"抖音"}]}}}`), text: "请前往抖音验证"},
		{name: "login in check", raw: ack(123, 0, `{"status_code":8}`), want: ErrNeedLogin},
		{name: "login in envelope", raw: imPb(nil).uint(3, 8).str(4, "expired"), want: ErrNeedLogin},
		{name: "login as JSON", raw: []byte(`{"status_code":8}`), want: ErrNeedLogin},
		{name: "verification", raw: ack(0, 3, `{"status_code":8610,"decision_conf":"{\"type\":\"verify\"}"}`), want: ErrVerifyRequired},
		{name: "envelope refusal", raw: imPb(nil).uint(3, 1).str(4, "invalid access param"), text: "invalid access param"},
		{name: "message refusal", raw: ack(0, 5, ""), text: "state 5"},
		{name: "no server ID", raw: ack(0, 0, ""), want: ErrWriteUnconfirmed},
		{name: "raw check 2 only", raw: ack(123, 0, `{"raw_check_code":2}`), want: ErrWriteUnconfirmed},
		{name: "JSON without a receipt", raw: []byte(`{"status_code":0}`), want: ErrWriteUnconfirmed},
		{name: "broken JSON", raw: []byte(`{"status_code":`), want: ErrWriteUnconfirmed},
		{name: "broken protobuf", raw: []byte{3}, want: ErrWriteUnconfirmed},
	} {
		id, err := parseIMSendResponse(tc.raw)
		if tc.want == nil && tc.text == "" {
			if err != nil || id != 123 {
				t.Errorf("%s: id=%d err=%v", tc.name, id, err)
			}
			continue
		}
		if err == nil || id != 0 || tc.want != nil && !errors.Is(err, tc.want) || !strings.Contains(err.Error(), tc.text) {
			t.Errorf("%s: id=%d err=%v", tc.name, id, err)
		}
		if tc.want != ErrWriteUnconfirmed && errors.Is(err, ErrWriteUnconfirmed) {
			t.Errorf("%s: a refusal is not unconfirmed: %v", tc.name, err)
		}
	}
}

// inboxPage is one gateway answer holding the infos of conversations.
func inboxPage(status uint64, infos ...imPb) []byte {
	body := imPb(nil).uint(2, 0)
	for _, info := range infos {
		body = body.bytes(1, imPb(nil).bytes(1, info))
	}
	return imPb(nil).uint(3, status).str(4, "denied").bytes(6, imPb(nil).bytes(imCmdInboxInit, body))
}

func TestGroupConversationSentAsGroup(t *testing.T) {
	group := imPb(nil).str(1, "g1").uint(2, 555).uint(3, 2).uint(8, 1)
	left := imPb(nil).str(1, "g2").uint(2, 556).uint(3, 2).uint(8, 0)
	single := imPb(nil).str(1, "0:1:1:2").uint(2, 557).uint(3, 1)
	c, tr := newTestSDKClient(t, func(*Request) (*Response, error) {
		return jsonResponse(string(inboxPage(0, group, left, single))), nil
	})
	_ = c.SetSession(model.Session{XTtToken: "tok"})
	chats, _, _, err := c.FetchIMConversations(context.Background(), 0)
	if err != nil || len(chats) != 2 || !chats[0].Group || chats[1].Group {
		t.Fatalf("chats = %+v, err = %v", chats, err)
	}
	for i, want := range []uint64{2, 1} {
		_, _ = c.SendDirectMessageApp(context.Background(), chats[i], "hi")
		var got uint64
		for _, f := range mustIMFields(t, tr.calls[len(tr.calls)-1].Body) {
			if f.n != 8 {
				continue
			}
			for _, g := range mustIMFields(t, mustIMFields(t, f.raw)[0].raw) {
				if g.n == 2 {
					got = g.v
				}
			}
		}
		if got != want {
			t.Errorf("%s: conversation_type = %d, want %d", chats[i].ID, got, want)
		}
	}
}

func TestInboxReportsFailures(t *testing.T) {
	good := imPb(nil).str(1, "0:1:1:2").uint(2, 5)
	for _, tc := range []struct {
		name string
		raw  []byte
		want error
	}{
		{"status with a body", inboxPage(5, good), &APIError{}},
		{"login in envelope", imPb(nil).uint(3, 8), ErrNeedLogin},
		{"login as JSON", []byte(`{"status_code":8}`), ErrNeedLogin},
		{"broken conversation", inboxPage(0, append(good[:len(good):len(good)], 0x0b)), errIMUnreadable},
		{"broken envelope", []byte{3}, errIMUnreadable},
	} {
		chats, _, _, err := parseIMInboxPage(tc.raw)
		var apiErr *APIError
		if _, api := tc.want.(*APIError); chats != nil || api && (!errors.As(err, &apiErr) || apiErr.StatusCode != 5) || !api && !errors.Is(err, tc.want) {
			t.Errorf("%s: chats=%v err=%v", tc.name, chats, err)
		}
	}
	empty := imPb(nil).uint(3, 0).bytes(6, imPb(nil).bytes(imCmdInboxInit, nil))
	if chats, _, more, err := parseIMInboxPage(empty); err != nil || more || len(chats) != 0 {
		t.Errorf("empty inbox: chats=%v more=%v err=%v", chats, more, err)
	}
}

func TestIMFallsBackToTheAnonymousDevice(t *testing.T) {
	c, tr := newTestSDKClient(t, func(*Request) (*Response, error) { return jsonResponse("x"), nil })
	_ = c.SetSession(model.Session{XTtToken: "tok"})
	_, _ = c.SendDirectMessageApp(context.Background(), IMConversation{ID: "a", ShortID: 1}, "x")
	req := tr.calls[0]
	ua := req.Headers["User-Agent"]
	if !strings.HasPrefix(ua, "com.ss.android.ugc.aweme/") {
		t.Errorf("User-Agent = %q", ua)
	}
	kv := map[string]string{}
	for _, f := range mustIMFields(t, req.Body) {
		if f.n == 15 {
			p := mustIMFields(t, f.raw)
			kv[string(p[0].raw)] = string(p[1].raw)
		}
	}
	if kv["session_did"] != "1234567890" || kv["user_agent"] != ua {
		t.Errorf("envelope identity = %v", kv)
	}
}
