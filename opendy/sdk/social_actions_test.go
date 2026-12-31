package sdk

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"github.com/margbug01/opendy/sdk/model"
)

func TestLikeAwemePostFormAndBoundDevice(t *testing.T) {
	c, tr := newTestSDKClient(t, func(r *Request) (*Response, error) {
		return jsonResponse(`{"status_code":0}`), nil
	})
	if err := c.SetSession(model.Session{
		Cookies:    map[string]string{"sessionid": "test-sess"},
		DeviceID:   "9999999999999999",
		InstallID:  "8888888888888888",
		DeviceType: "sdk_gphone64_arm64",
		UserAgent:  "app-ua",
	}); err != nil {
		t.Fatal(err)
	}
	if err := c.LikeAweme(context.Background(), "7695399441692309370", true); err != nil {
		t.Fatal(err)
	}
	if len(tr.calls) != 1 {
		t.Fatalf("expected 1 call, got %d", len(tr.calls))
	}
	req := tr.calls[0]
	if req.Method != http.MethodPost {
		t.Fatalf("method = %s, want POST", req.Method)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatal(err)
	}
	if u.Path != videoDiggPath {
		t.Fatalf("path = %s", u.Path)
	}
	// URL query must carry the session's bound device id (from session_device_test helper or inline)
	if q := u.Query().Get("device_id"); q != "9999999999999999" {
		t.Fatalf("query device_id = %q, want session bound device", q)
	}
	vals, err := url.ParseQuery(string(req.Body))
	if err != nil {
		t.Fatal(err)
	}
	if vals.Get("aweme_id") != "7695399441692309370" || vals.Get("type") != "1" || vals.Get("channel_id") != "5200" {
		t.Fatalf("unexpected form: %v", vals)
	}
	if req.Headers["Content-Type"] != formContentType {
		t.Fatalf("content-type = %q", req.Headers["Content-Type"])
	}

	// unlike maps to type=0
	if err := c.LikeAweme(context.Background(), "7695399441692309370", false); err != nil {
		t.Fatal(err)
	}
	vals2, _ := url.ParseQuery(string(tr.calls[1].Body))
	if vals2.Get("type") != "0" {
		t.Fatalf("unlike type = %s, want 0", vals2.Get("type"))
	}
}

func TestLikeAwemeAndCommentValidation(t *testing.T) {
	c, _ := newTestSDKClient(t, func(r *Request) (*Response, error) {
		return jsonResponse(`{"status_code":0}`), nil
	})
	if err := c.LikeAweme(context.Background(), "", true); err == nil {
		t.Fatal("expected error for empty aweme_id")
	}
	if err := c.LikeComment(context.Background(), "", "123", true); err == nil {
		t.Fatal("expected error for empty aweme_id on comment")
	}
	if err := c.LikeComment(context.Background(), "456", "", true); err == nil {
		t.Fatal("expected error for empty comment_id")
	}
}

func TestLikeCommentQueryMapping(t *testing.T) {
	c, tr := newTestSDKClient(t, func(r *Request) (*Response, error) {
		return jsonResponse(`{"status_code":0}`), nil
	})
	if err := c.LikeComment(context.Background(), "100", "200", true); err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(tr.calls[0].URL)
	q := u.Query()
	if tr.calls[0].Method != http.MethodGet || u.Path != commentDiggPath {
		t.Fatalf("unexpected method/path: %s %s", tr.calls[0].Method, u.Path)
	}
	if q.Get("cid") != "200" || q.Get("aweme_id") != "100" || q.Get("digg_type") != "1" || q.Get("channel_id") != "0" {
		t.Fatalf("unexpected query: %v", q)
	}

	if err := c.LikeComment(context.Background(), "100", "200", false); err != nil {
		t.Fatal(err)
	}
	u2, _ := url.Parse(tr.calls[1].URL)
	if u2.Query().Get("digg_type") != "2" {
		t.Fatalf("cancel comment like digg_type = %s, want 2", u2.Query().Get("digg_type"))
	}
}
