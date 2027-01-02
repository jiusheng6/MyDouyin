package hg

import (
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/beilunyang/openhongguo/sdk"
)

type deviceLoginTransport func(*http.Request) (*http.Response, error)

func (f deviceLoginTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func loginDeviceClient(t *testing.T, transport deviceLoginTransport) *Client {
	t.Helper()
	c, err := New(Config{ProfileDir: t.TempDir(), Direct: true, PlaybackConfigURL: "-"})
	if err != nil {
		t.Fatal(err)
	}
	tr := newSDKTransport(true)
	tr.client.Transport = transport
	c.sdk, err = sdk.NewClient(sdk.Options{
		Transport: tr, ProfileStore: c.profiles, RetryAttempts: 1, DeviceResets: sdk.Int(0),
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// Registration succeeds, but the unrelated search suggestion request fails.
func registeredDeviceResponse(r *http.Request) (*http.Response, error) {
	code, body := http.StatusNotFound, "{}"
	if r.URL.Path == "/service/2/device_register/" {
		code = http.StatusOK
		body = `{"device_id":7100000000000099,"install_id":7200000000000099,"device_id_str":"7100000000000099","install_id_str":"7200000000000099"}`
	}
	return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestLoginDeviceDNSRetry(t *testing.T) {
	dials := 0
	c := loginDeviceClient(t, func(r *http.Request) (*http.Response, error) {
		dials++
		if dials <= 2 { // the usual host and the spare one
			return nil, &net.DNSError{Name: r.URL.Hostname(), Err: "sensitive network detail", IsNotFound: true}
		}
		return registeredDeviceResponse(r)
	})
	s, f := newTestAccount(t)
	s.device = NewAccountService(c).device
	const profile = "/reading/user/info/v1/"
	f.handle(profile, profileOK)
	cookies := map[string]string{"sessionid": "fixture"}
	_, err := s.CompleteCookieLogin(t.Context(), cookies)
	hint := DeviceSetupHint(err)
	if !errors.Is(err, ErrDeviceNotReady) || !errors.Is(err, sdk.ErrTransport) ||
		!strings.Contains(hint, "log5-applog-lq.fqnovel.com") || strings.Contains(hint, "sensitive") || err.Error() != hint {
		t.Fatalf("unexpected device error %v, hint %q", err, hint)
	}
	if dials != 2 || f.count(profile) != 0 || s.LoggedIn() {
		t.Fatalf("unexpected early request or login, dials=%d, profile=%d", dials, f.count(profile))
	}
	if _, err := os.Stat(s.sessionPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("an unverified session was written")
	}
	acc, err := s.CompleteCookieLogin(t.Context(), cookies)
	if err != nil || acc.BizUserID != "7001" || !s.LoggedIn() || f.count(profile) != 1 {
		t.Fatalf("retry did not verify the same session: %v", err)
	}
}

func TestLoginDevicePartialProfile(t *testing.T) {
	for _, tc := range []struct{ name, dev, install string }{
		{"missing_device", "", "222"}, {"missing_install", "111", ""}, {"zero_install", "111", "0"}, {"zero_device", "0", "222"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := loginDeviceClient(t, registeredDeviceResponse)
			p, err := sdk.NewAnonymousDeviceProfile(nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			p.DeviceID, p.InstallID = tc.dev, tc.install
			if err := c.profiles.Save(t.Context(), p); err != nil {
				t.Fatal(err)
			}
			id, err := NewAccountService(c).device(t.Context())
			if err != nil || id.DeviceID != "7100000000000099" || id.InstallID != "7200000000000099" || id.CDID != p.CDID {
				t.Fatalf("did not complete the existing device profile: %v", err)
			}
		})
	}
}

func TestLoginDeviceStorageHint(t *testing.T) {
	cause := &os.PathError{Op: "open", Path: "private path", Err: os.ErrPermission}
	err := deviceSetupFailure(t.Context(), cause, false)
	if !errors.Is(err, os.ErrPermission) || !errors.Is(err, ErrDeviceNotReady) || !strings.Contains(DeviceSetupHint(err), "权限") || strings.Contains(err.Error(), "private") {
		t.Errorf("unexpected storage error %v", err)
	}
}

func TestLoginAccountServiceUnavailable(t *testing.T) {
	for status, want := range map[int]error{503: ErrAccountNetwork, 408: ErrAccountNetwork, 429: ErrAccountBusy} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			s, f := newTestAccount(t)
			f.handle("/reading/user/info/v1/", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) })
			_, err := s.CompleteCookieLogin(t.Context(), map[string]string{"sessionid": "fixture"})
			if !errors.Is(err, want) || s.LoggedIn() || f.count("/reading/user/info/v") != 0 || LoginRateLimited(err) != (status == 429) {
				t.Fatalf("temporary account error = %v, logged in=%v", err, s.LoggedIn())
			}
		})
	}
}

func TestLoginDeviceEmptyProfile(t *testing.T) {
	for _, data := range []string{"{}", "null"} {
		c := loginDeviceClient(t, registeredDeviceResponse)
		if err := os.WriteFile(c.profilePath, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		s := NewAccountService(c)
		if err := s.PrepareLogin(t.Context()); err != nil {
			t.Fatal(err)
		}
		p, err := c.profiles.Load(t.Context())
		if err != nil || !deviceReady(p) || p.CDID == "" || p.OpenUDID == "" || p.ReqID == "" {
			t.Fatalf("uninitialized profile after recovery: %v", err)
		}
	}
}
