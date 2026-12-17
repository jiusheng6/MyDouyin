package app

import (
	"context"
	"net/url"
	"strings"
	"testing"
)

func TestHanimeBrowserPage(t *testing.T) {
	u, _ := url.Parse("https://hanime1.me/search?page=1&query=%22%3B")
	calls := 0
	status, html, err := readHanimePage(context.Background(), u, func(_ context.Context, js string) (any, error) {
		if strings.Contains(js, "document.cookie") || strings.Contains(js, "localStorage") || !strings.Contains(js, "location.origin !== 'https://hanime1.me'") || !strings.Contains(js, "mode: 'same-origin'") || !strings.Contains(js, "redirect: 'error'") {
			t.Fatal("website boundary")
		}
		calls++
		if calls == 1 {
			return "loading", nil
		}
		return "<html>ready</html>", nil
	})
	if err != nil || status != 200 || html != "<html>ready</html>" || calls != 2 {
		t.Fatal(status, calls, err)
	}
	for _, answer := range []string{"verify", "blocked", "failed", "large", "invalid"} {
		calls = 0
		_, data, err := readHanimePage(context.Background(), u, func(context.Context, string) (any, error) { calls++; return answer, nil })
		if err == nil || data != "" || calls != 1 {
			t.Fatalf("response %q not stopped: calls %d err %v", answer, calls, err)
		}
	}
}

func TestHanimeBrowserCommentType(t *testing.T) {
	for _, item := range []struct {
		path, data string
		valid      bool
	}{
		{"/loadComment?type=video&id=2", `{"comments":"safe"}`, true},
		{"/loadReplies?id=1", `{"replies":"safe"}`, true},
		{"/loadReplies?id=1", "<html></html>", false},
		{"/loadReplies?id=1", "{bad", false},
		{"/search?page=1", `{"replies":"unexpected"}`, false},
	} {
		u, _ := url.Parse("https://hanime1.me" + item.path)
		_, _, err := readHanimePage(t.Context(), u, func(context.Context, string) (any, error) { return item.data, nil })
		if (err == nil) != item.valid {
			t.Errorf("path %s, valid %v: %v", item.path, item.valid, err)
		}
	}
}

func TestHanimeBrowserNoAccess(t *testing.T) {
	never := func(context.Context, string) (any, error) { t.Fatal("unexpected page call"); return nil, nil }
	u, _ := url.Parse("https://example.org/")
	if _, _, err := readHanimePage(context.Background(), u, never); err == nil {
		t.Fatal("foreign page")
	}
	u, _ = url.Parse("https://hanime1.me/")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := readHanimePage(ctx, u, never); err == nil {
		t.Fatal("ignored cancellation")
	}
	if _, err := (&hanimeBrowser{}).Cookies(u); err == nil {
		t.Fatal("website cookies must stay in browser")
	}
}
