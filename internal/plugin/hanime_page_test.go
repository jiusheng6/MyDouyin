package plugin

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

type hanimeReaderFunc func(context.Context, *url.URL) (int, string, error)

func (f hanimeReaderFunc) HanimePage(ctx context.Context, u *url.URL) (int, string, error) {
	return f(ctx, u)
}

func (hanimeReaderFunc) Cookies(*url.URL) ([]*http.Cookie, error) {
	panic("desktop page accessed browser cookies")
}

func TestHanimePageAllowed(t *testing.T) {
	for _, path := range []string{"/", "/search?page=1", "/search?page=2&query=A%26%E4%B8%AD", `/search?page=1&genre=MMD&sort=本週排行`, "/watch?v=123456789012345",
		"/loadComment?type=video&id=42", "/loadComment?type=video&id=42&offset=100", "/loadReplies?id=4"} {
		u, err := url.Parse("https://hanime1.me" + path)
		if err != nil || !HanimePageAllowed(u) {
			t.Errorf("rejected %q", path)
		}
	}
	for _, raw := range []string{
		"http://hanime1.me/", "https://hanime1.me:443/", "https://user@hanime1.me/", "https://hanime1.me.bad.invalid/",
		"https://cdn.hanime1.me/", "https://hembed.com/", "https://hanime1.me/?v=5", "https://hanime1.me/#x",
		"https://hanime1.me/logout", "https://hanime1.me/%77atch?v=1", "https://hanime1.me/watch?v=0",
		"https://hanime1.me/watch?v=012", "https://hanime1.me/watch?v=1234567890123456", "https://hanime1.me/watch?v=1&v=2",
		"https://hanime1.me/watch?v=1&query=2", "https://hanime1.me/search?query=alone", "https://hanime1.me/search?page=-2",
		"https://hanime1.me/search?page=1&next=2", "https://hanime1.me/search?page=1&query=a&query=b",
		"https://hanime1.me/search?page=1&query=%00", "https://hanime1.me/search?page=1&query=%zz",
		"https://hanime1.me/search?page=1&genre=a&genre=b", "https://hanime1.me/search?page=1&sort=%0d",
		"https://hanime1.me/loadComment?type=user&id=1", "https://hanime1.me/loadComment?type=video&id=0",
		"https://hanime1.me/loadComment?type=video&id=3&offset=0", "https://hanime1.me/loadComment?type=video&id=42&id=2",
		"https://hanime1.me/loadComment?type=video&id=4&next=1", "https://hanime1.me/loadReplies?id=1&extra=1",
		"https://hanime1.me/loadReplies?id=foo", "https://hanime1.me/loadReplies?id=01",
		"https://hanime1.me/search?page=1&query=" + strings.Repeat("x", 8192),
	} {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if HanimePageAllowed(u) {
			t.Errorf("allowed %q", raw)
		}
	}
}

func TestHanimeBrowserPages(t *testing.T) {
	inst := hanimeInstance(t, func(*http.Request) (int, string) {
		t.Error("browser page fell through to the network transport")
		return 500, ""
	})
	reader := hanimeReaderFunc(func(ctx context.Context, u *url.URL) (int, string, error) {
		switch u.Path {
		case "/":
			return 200, `<a href="/user/42" id="user-modal-trigger"></a><span id="user-modal-name">Example</span>`, nil
		case "/watch":
			return 429, "busy", nil
		case "/search":
			return 403, "<title>Just a moment...</title>", nil
		default:
			t.Errorf("unexpected page %s", u)
			return 500, "", nil
		}
	})
	if !UseWebSession(inst, reader) {
		t.Fatal("cannot attach page reader")
	}
	if account, err := inst.AuthStatus(t.Context()); err != nil || account.UserID != "42" {
		t.Fatalf("account = %+v, %v", account, err)
	}
	if _, err := inst.Detail(t.Context(), "42"); err == nil || !strings.Contains(err.Error(), "请求过多") {
		t.Fatalf("unexpected detail error: %v", err)
	}
	client := inst.(*scriptInstance).net.client
	resp, err := client.Get("https://hanime1.me/search?page=1&query=test")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != 403 || len(resp.Header) != 1 || resp.Header.Get("Content-Type") != "text/html; charset=utf-8" ||
		string(body) != "<title>Just a moment...</title>" || resp.ContentLength != int64(len(body)) {
		t.Fatalf("unexpected browser response: %+v, %v", resp, err)
	}
}

func TestHanimeBrowserPageLimits(t *testing.T) {
	inst := hanimeBundleInstance(t)
	client := inst.(*scriptInstance).net.client
	UseWebSession(inst, hanimeReaderFunc(func(context.Context, *url.URL) (int, string, error) {
		t.Error("unexpected page request")
		return 200, "", nil
	}))
	for _, spec := range []struct{ method, path, host, body string }{
		{"GET", "/account", "", ""}, {"GET", "/", "outside.invalid", ""},
		{"POST", "/", "", ""}, {"GET", "/", "", "unexpected"},
	} {
		req, err := http.NewRequest(spec.method, "https://hanime1.me"+spec.path, strings.NewReader(spec.body))
		if err != nil {
			t.Fatal(err)
		}
		req.Host = spec.host
		if resp, err := client.Do(req); err == nil {
			resp.Body.Close()
			t.Errorf("allowed %+v", spec)
		}
	}
	for _, status := range []int{100, 302, 600, 200} {
		UseWebSession(inst, hanimeReaderFunc(func(context.Context, *url.URL) (int, string, error) {
			if status == 200 {
				return status, strings.Repeat("x", HanimePageMaxBytes+1), nil
			}
			return status, "", nil
		}))
		if resp, err := client.Get("https://hanime1.me/"); err == nil {
			resp.Body.Close()
			t.Errorf("accepted invalid browser response %d", status)
		}
	}
}

func TestHanimeBrowserRevocation(t *testing.T) {
	inst := hanimeBundleInstance(t)
	started := make(chan struct{})
	UseWebSession(inst, hanimeReaderFunc(func(ctx context.Context, _ *url.URL) (int, string, error) {
		close(started)
		<-ctx.Done()
		return 200, "late response", nil
	}))
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://hanime1.me/", nil)
		resp, err := inst.(*scriptInstance).net.client.Do(req)
		if resp != nil {
			resp.Body.Close()
		}
		done <- err
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("browser request did not start")
	}
	UseWebSession(inst, nil)
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("revoked browser response returned %v", err)
		}
	case <-ctx.Done():
		t.Fatal("browser request was not canceled")
	}
}
