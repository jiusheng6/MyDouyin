package core

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"douyin/internal/dy"
)

func newQR970Mode(t *testing.T, now *time.Time, eval func(context.Context, string, string) (WebResult, error)) *dyMode {
	t.Helper()
	dir := t.TempDir()
	return &dyMode{
		e:       &env{profileDir: dir, settings: openSettings(filepath.Join(dir, "settings.json"))},
		pages:   newCursorPages[dy.Video](),
		notes:   newCursorPages[dy.Comment](),
		videos:  newVideoCache(),
		users:   newUserCache(),
		nowFunc: func() time.Time { return *now },
		qrEval:  eval,
	}
}

// #970: sso.douyin.com now redirects to www.douyin.com, so its QR call reads HTML and answers ok:false.
// That stage has failed: the web login page is asked in the same poll, not after more empty polls.
func TestDouyinQRDeadSSOHandsOverToTheWebPageAtOnce(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	var pages []string
	m := newQR970Mode(t, &now, func(_ context.Context, pageURL, _ string) (WebResult, error) {
		pages = append(pages, pageURL)
		switch {
		case strings.HasPrefix(pageURL, "https://sso.douyin.com/"):
			return WebResult{Value: []byte(`{"ok":false,"errorCode":-1,"description":"Unexpected token '<', \"<!DOCTYPE \"... is not valid JSON"}`)}, nil
		case pageURL == dy.LoginURL:
			return WebResult{Value: []byte(`{"src":"data:image/png;base64,V0VC","scanned":false,"expired":false,"verify":false}`)}, nil
		default:
			return WebResult{Value: []byte(`{"src":"","scanned":false,"expired":false,"verify":false}`)}, nil
		}
	})
	start, err := m.QRStart(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := m.QRPoll(t.Context(), start.SessionID); p.QRURL != "" {
		t.Fatalf("creator #1 = %+v, want no code yet", p)
	}
	now = now.Add(2 * time.Second)
	p, err := m.QRPoll(t.Context(), start.SessionID) // creator #2 -> SSO fails -> web page
	if err != nil || p.Status != QRWaiting || p.QRURL != "data:image/png;base64,V0VC" {
		t.Fatalf("second poll = %+v, %v; pages=%v", p, err, pages)
	}
	if n := len(pages); n != 4 || !strings.HasPrefix(pages[2], "https://sso.douyin.com/") || pages[3] != dy.LoginURL {
		t.Fatalf("pages asked = %v, want creator, creator, sso, web", pages)
	}
}

// #970: the final failure speaks to a phone as well as a TV and names the page that gave no code.
func TestDouyinQRFailureSaysWhichPageGaveNoCode(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	m := newQR970Mode(t, &now, func(_ context.Context, pageURL, _ string) (WebResult, error) {
		if strings.HasPrefix(pageURL, "https://sso.douyin.com/") {
			return WebResult{Value: []byte(`{"ok":false,"errorCode":-1}`)}, nil
		}
		return WebResult{Value: []byte(`{"src":"","scanned":false,"expired":false,"verify":false}`)}, nil
	})
	start, err := m.QRStart(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var last QRPoll
	for range 6 {
		now = now.Add(dyQRWebTimeout / 3)
		if last, err = m.QRPoll(t.Context(), start.SessionID); err != nil || last.Status == QRFailed {
			break
		}
	}
	if err != nil || last.Status != QRFailed {
		t.Fatalf("last poll = %+v, %v; want failed", last, err)
	}
	for _, word := range []string{"电视", "左侧", "下方"} {
		if strings.Contains(last.Message, word) {
			t.Fatalf("message %q speaks only to the TV (%q)", last.Message, word)
		}
	}
	if !strings.Contains(last.Message, "网页登录页未显示二维码") || !strings.Contains(last.Message, "网页登录") {
		t.Fatalf("message %q should name the page and offer the web login", last.Message)
	}
}

// #970: a page that keeps timing out is named as such once the code never comes.
func TestDouyinQRFailureNamesATimedOutPage(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	m := newQR970Mode(t, &now, func(_ context.Context, pageURL, _ string) (WebResult, error) {
		now = now.Add(dyQRStageEvalTimeout)
		if strings.HasPrefix(pageURL, "https://sso.douyin.com/") {
			return WebResult{Value: []byte(`{"ok":false}`)}, nil
		}
		return WebResult{}, context.DeadlineExceeded
	})
	start, err := m.QRStart(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var last QRPoll
	for range 10 {
		if last, err = m.QRPoll(t.Context(), start.SessionID); err != nil || last.Status == QRFailed {
			break
		}
	}
	if err != nil || last.Status != QRFailed || !strings.Contains(last.Message, "网页登录页加载超时") {
		t.Fatalf("last poll = %+v, %v; want the web page's timeout named", last, err)
	}
}

// #1994: on a slow TV the web login page shows its code 34s in. Polls that find none while it loads
// do not end the login, and one that never comes still ends it.
func TestDouyinQRWaitsForASlowWebPage(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name  string
		shown time.Duration // when the web page has its code; 0 is never
		want  string
	}{
		{"code after 34s", 34 * time.Second, QRWaiting},
		{"no code", 0, QRFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := start
			m := newQR970Mode(t, &now, func(_ context.Context, pageURL, _ string) (WebResult, error) {
				if strings.HasPrefix(pageURL, "https://sso.douyin.com/") {
					return WebResult{Value: []byte(`{"ok":false,"errorCode":-1}`)}, nil
				}
				if pageURL == dy.LoginURL && tc.shown > 0 && now.Sub(start) >= tc.shown {
					return WebResult{Value: []byte(`{"src":"data:image/png;base64,V0VC"}`)}, nil
				}
				return WebResult{Value: []byte(`{"src":""}`)}, nil
			})
			s, err := m.QRStart(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			var p QRPoll
			for p.QRURL == "" && p.Status != QRFailed && now.Sub(start) < 2*time.Minute {
				now = now.Add(2 * time.Second)
				if p, err = m.QRPoll(t.Context(), s.SessionID); err != nil {
					t.Fatal(err)
				}
				if p.Status == QRWaiting && p.QRURL == "" && now.Sub(start) > 10*time.Second && !strings.Contains(p.Message, "网页登录") {
					t.Fatalf("message while waiting = %q, want it to offer the web login", p.Message)
				}
			}
			took := now.Sub(start)
			if p.Status != tc.want || (tc.shown > 0 && p.QRURL == "") {
				t.Fatalf("after %v: %+v, want %s", took, p, tc.want)
			}
			if tc.want == QRFailed && (took < 60*time.Second || took > 90*time.Second) {
				t.Fatalf("gave up after %v, want 60-90s", took)
			}
		})
	}
}
