package sdk

import (
	"context"
	"strings"
	"testing"

	"github.com/margbug01/opendy/sdk/model"
)

func TestSessionBoundDeviceOverridesQueryAndUA(t *testing.T) {
	c, tr := newTestSDKClient(t, func(req *Request) (*Response, error) {
		return jsonResponse(`{"status_code":0,"data":[],"has_more":0}`), nil
	})
	err := c.SetSession(model.Session{
		Cookies:    map[string]string{"sessionid": "sess-cookie-1"},
		DeviceID:   "3110944615751059",
		InstallID:  "3110944615755155",
		DeviceType: "sdk_gphone64_arm64",
		UserAgent:  "com.ss.android.ugc.aweme/410701 custom-bound-ua",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Search(context.Background(), "猫", 0, 10); err != nil {
		t.Fatal(err)
	}
	if len(tr.calls) != 1 {
		t.Fatalf("calls = %d, want 1", len(tr.calls))
	}
	req := tr.calls[0]
	u := req.URL
	for key, want := range map[string]string{
		"device_id":   "3110944615751059",
		"iid":         "3110944615755155",
		"device_type": "sdk_gphone64_arm64",
	} {
		if !strings.Contains(u, key+"="+want) {
			t.Errorf("URL missing %s=%s: %s", key, want, u)
		}
	}
	if strings.Contains(u, "device_id=1234567890") {
		t.Errorf("profile device_id leaked into URL: %s", u)
	}
	if req.Headers["User-Agent"] != "com.ss.android.ugc.aweme/410701 custom-bound-ua" {
		t.Errorf("User-Agent = %q", req.Headers["User-Agent"])
	}
	if !strings.Contains(req.Headers["Cookie"], "sessionid=sess-cookie-1") {
		t.Errorf("Cookie missing session cookie")
	}
	if req.Headers["X-Gorgon"] == "" {
		t.Errorf("X-Gorgon signature missing")
	}
}

func TestSessionWithoutBoundDeviceUsesProfile(t *testing.T) {
	c, tr := newTestSDKClient(t, func(req *Request) (*Response, error) {
		return jsonResponse(`{"status_code":0,"data":[]}`), nil
	})
	if err := c.SetSession(model.Session{Cookies: map[string]string{"sessionid": "abc"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Search(context.Background(), "test", 0, 5); err != nil {
		t.Fatal(err)
	}
	u := tr.calls[0].URL
	if !strings.Contains(u, "device_id=1234567890") || !strings.Contains(u, "iid=1234567891") {
		t.Errorf("expected profile device identity in URL, got %s", u)
	}
	if strings.Contains(u, "custom-bound") {
		t.Errorf("unexpected bound override in %s", u)
	}
}

func TestSessionClonePreservesBoundDeviceFields(t *testing.T) {
	s := model.Session{
		Cookies:    map[string]string{"sessionid": "x"},
		DeviceID:   "d1",
		InstallID:  "i1",
		DeviceType: "m1",
		UserAgent:  "ua1",
	}
	cp := s.Clone()
	if cp.DeviceID != "d1" || cp.InstallID != "i1" || cp.DeviceType != "m1" || cp.UserAgent != "ua1" {
		t.Fatalf("Clone lost bound device fields: %+v", cp)
	}
}

func TestBoundSessionKeepsAnonymousDeviceApart(t *testing.T) {
	c, tr := newTestSDKClient(t, func(*Request) (*Response, error) {
		r := jsonResponse(`{"status_code":0,"data":[]}`)
		r.Cookies["ttreq"] = "bound-ttreq"
		return r, nil
	})
	store := c.profileStore.(*testProfileStore)
	store.p.TTReq = "anon-ttreq"
	search := func(s model.Session) string {
		t.Helper()
		if err := c.SetSession(s); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Search(context.Background(), "x", 0, 1); err != nil {
			t.Fatal(err)
		}
		return tr.calls[len(tr.calls)-1].Headers["Cookie"]
	}
	if got := search(model.Session{Cookies: map[string]string{"sessionid": "s"}, DeviceID: "9", InstallID: "8"}); got != "install_id=8; sessionid=s" {
		t.Errorf("bound Cookie = %q", got)
	}
	if store.p.TTReq != "anon-ttreq" {
		t.Errorf("bound device's cookies saved on the anonymous profile: %q", store.p.TTReq)
	}
	if got := search(model.Session{Cookies: map[string]string{"sessionid": "s"}}); got != "install_id=1234567891; sessionid=s; ttreq=anon-ttreq" {
		t.Errorf("ordinary Cookie = %q", got)
	}
}
