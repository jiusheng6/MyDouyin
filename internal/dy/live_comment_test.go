package dy

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
	"testing"
)

func TestSendLiveCommentRequiresExplicitConfirmation(t *testing.T) {
	room := Live{RoomID: "7709459422975970086", WebRID: "615189692839"}
	for _, tc := range []struct {
		body string
		want string
	}{
		{`{"status_code":0,"data":{"msg_id_str":"7700000000000000001","content":"你好吗? 👋","user":{"nickname":"小明"}}}`, ""},
		{`{"status_code":50001,"data":{"prompts":"禁止发言"}}`, "禁止发言"},
		{`{"status_code":50008}`, "评论超出抖音的字数限制"},
		{`{"status_code":123,"status_msg":"发言受限","data":{"msg_id":42}}`, "发言受限"},
		{`{"status_code":123,"data":{"toast":"请稍后再试"}}`, "请稍后再试"},
		{`{"data":{"status_code":0}}`, "没收到抖音的发送确认"},
	} {
		calls := 0
		msg, err := SendLiveComment(t.Context(), func(_ context.Context, js string) (any, error) {
			calls++
			if !strings.Contains(js, `["615189692839","7709459422975970086","你好吗? 👋",false]`) || !strings.Contains(js, "/webcast/room/chat/") {
				t.Fatal("missing room or text in the page request")
			}
			result, _ := json.Marshal(map[string]any{"http": 200, "body": tc.body})
			return string(result), nil
		}, room, " 你好吗? 👋 ", false)
		if calls != 1 {
			t.Fatalf("sent %d times", calls)
		}
		if tc.want != "" {
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got error %v, want %q", err, tc.want)
			}
		} else if err != nil || msg.ID != 7700000000000000001 || msg.Text != "你好吗? 👋" || msg.User != "小明" {
			t.Fatalf("message %+v, error %v", msg, err)
		}
	}
	_, err := SendLiveComment(t.Context(), func(context.Context, string) (any, error) {
		t.Fatal("an oversized draft should not reach the page")
		return nil, nil
	}, room, strings.Repeat("👋", LiveCommentLimit+1), false)
	if err == nil {
		t.Fatal("expected a draft length error")
	}
}

func TestLiveCommentValidation(t *testing.T) {
	for _, txt := range []string{"", "a\nb", strings.Repeat("字", 51)} {
		if ValidateLiveComment(txt) == nil {
			t.Fatal("invalid draft was allowed")
		}
	}
}

func TestLiveCommentSelfSeePresence(t *testing.T) {
	for _, data := range []string{`{"msg_id":1}`, `{"msg_id":1,"content_self_see_status":null}`, `{"msg_id":1,"content_self_see_status":0}`} {
		msg, err := liveCommentReceipt([]byte(`{"status_code":0,"data":` + data + `}`))
		if err != nil || msg.HasSelfSeeStatus != strings.Contains(data, ":0") {
			t.Fatal("missing signal was treated as an explicit zero")
		}
	}
}

func TestLiveCommentReceiptExactIDs(t *testing.T) {
	for _, data := range []string{
		`{"msg_id":7700000000000000001,"user":{"id":7200000000000000003}}`,
		`{"msg_id":"7700000000000000001","user":{"id":"7200000000000000003"}}`,
		`{"msg_id_str":"7700000000000000001","msg_id":7700000000000000000,"user":{"id_str":"7200000000000000003","id":7200000000000000000}}`,
	} {
		msg, err := liveCommentReceipt([]byte(`{"status_code":0,"data":` + data + `}`))
		if err != nil || msg.ID != 7700000000000000001 || msg.UserID != 7200000000000000003 {
			t.Fatalf("data %s: message %+v, error %v", data, msg, err)
		}
	}
	for _, data := range []string{
		`null`, `{}`, `{"msg_id_str":"0"}`, `{"msg_id":-1}`, `{"msg_id":"12.7"}`,
		`{"msg_id":18446744073709551616}`, `{"msg_id_str":"bad","msg_id":42}`,
		`{"content":"发言","user":{"id":42}}`,
	} {
		msg, err := liveCommentReceipt([]byte(`{"status_code":0,"data":` + data + `}`))
		if !errors.Is(err, ErrLiveCommentUnconfirmed) || msg.ID != 0 {
			t.Fatalf("unexpected confirmation for %s: %+v, error %v", data, msg, err)
		}
	}
}

func TestSendLiveCommentDoesNotReplay(t *testing.T) {
	for _, tc := range []struct {
		reply string
		want  error
	}{
		{"", ErrLiveCommentUnconfirmed},
		{`{}`, ErrLiveCommentUnconfirmed},
		{`{"http":200,"body":"<html>"}`, ErrLiveCommentUnconfirmed},
		{`{"http":200,"body":"{\"status_code\":0}"}`, ErrLiveCommentUnconfirmed},
		{`{"http":503,"body":"{\"status_code\":0,\"data\":{\"msg_id\":42}}"}`, ErrLiveCommentUnconfirmed},
		{`{"http":200,"passport":"{\"account_flow\":\"verify\"}"}`, ErrVerifyPassport},
		{`{"http":200,"captcha":true}`, ErrVerify},
		{`{"http":401}`, ErrNeedLogin},
		{`{"http":200,"body":"{\"status_code\":8}"}`, ErrNeedLogin},
	} {
		calls := 0
		msg, err := SendLiveComment(t.Context(), func(context.Context, string) (any, error) {
			calls++
			if tc.reply == "" {
				return nil, context.DeadlineExceeded
			}
			return tc.reply, nil
		}, Live{RoomID: "12", WebRID: "34"}, "发言", false)
		if calls != 1 || msg.ID != 0 || !errors.Is(err, tc.want) {
			t.Fatalf("reply %s: %d sends, message %+v, error %v", tc.reply, calls, msg, err)
		}
	}
}

func TestSendLiveCommentPageReady(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node for the isolated live room")
	}
	msg, err := SendLiveComment(t.Context(), func(ctx context.Context, code string) (any, error) {
		script := `
const assert = require('node:assert/strict');
const location = {origin:'https://live.douyin.com', pathname:'/34'};
const document = {readyState:'loading'}, window = {bdms:{}};
const screen = {width:800,height:600}, navigator = {language:'zh-CN', cookieEnabled:true, platform:'Win32',
  userAgent:'Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/144.0.15.0 Safari/537.36 Edg/144.0.0.0'};
let sends = 0;
class XMLHttpRequest {
  open(method, href) {
    assert.equal(method, 'GET');
    const url = new URL(href);
    assert.equal(url.origin + url.pathname, 'https://live.douyin.com/webcast/room/chat/');
    assert.equal(url.searchParams.get('room_id'), '7700000000000000001');
    assert.equal(url.searchParams.get('content'), '甲&乙+ 👋');
    assert.equal(url.searchParams.get('enter_from'), 'link_share');
    assert.equal(url.searchParams.get('browser_name'), 'Chrome');
    assert.equal(url.searchParams.get('browser_version'), '144.0.15.0');
    assert.equal(url.searchParams.get('os_name'), 'Windows');
    assert.equal(url.searchParams.get('os_version'), '10');
    assert.equal(url.searchParams.get('rtf_content'), '');
    assert.equal(url.searchParams.get('paste_edit_method'), 'paste');
  }
  setRequestHeader(key, value) { if (key === 'Cache-Control') this.cache = value; }
  getResponseHeader() { return null; }
  send() {
    sends++;
    assert.equal(this.withCredentials, true);
    assert.match(this.cache, /no-store/);
    this.status = 200;
    this.responseText = '{"status_code":0,"data":{"msg_id":7700000000000000003,"content_self_see_status":1}}';
    this.onload();
  }
}
const submit = async () => {` + code + `};
(async () => {
  assert.ok(JSON.parse(await submit()).error);
  document.readyState = 'interactive';
  window.bdms = null;
  assert.ok(JSON.parse(await submit()).error);
  window.bdms = {};
  location.pathname = '/35';
  assert.ok(JSON.parse(await submit()).error);
  assert.equal(sends, 0);
  location.pathname = '/34';
  assert.ok(JSON.parse(await submit()).error);
  window.myDouyinSameRoom = id => id === '7700000000000000001';
  console.log(await submit());
  assert.equal(sends, 1);
})().catch(e => {console.error(e); process.exitCode = 1;});`
		cmd := exec.CommandContext(ctx, node, "-")
		cmd.Stdin = strings.NewReader(script)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("mock room: %v: %s", err, out)
		}
		return string(out), nil
	}, Live{RoomID: "7700000000000000001", WebRID: "34"}, "甲&乙+ 👋", true)
	if err != nil || msg.ID != 7700000000000000003 || msg.SelfSeeStatus != 1 {
		t.Fatalf("message %+v, error %v", msg, err)
	}
}
