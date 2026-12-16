package webbrowser

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"douyin/internal/dy"
	"douyin/internal/tiktok"
)

const (
	verifyURL = "https://www.tiktok.com/explore"
	testState = `[{"origin":"https://www.tiktok.com","localStorage":[{"name":"test","value":"saved"}],"indexedDB":[]}]`
	testFrame = "0123456789abcdef0123456789abcdef"
	challenge = `{"state":"challenge","frame":"` + testFrame + `","image":"data:image/jpeg;base64,/9j/2Q=="}`
)

func verificationStore(t *testing.T) (*tiktok.WebCookieStore, []dy.Cookie) {
	t.Helper()
	key := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(key, bytes.Repeat([]byte{19}, 32), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := tiktok.OpenWebCookieStore(t.TempDir(), key)
	if err != nil {
		t.Fatal(err)
	}
	seeds := []dy.Cookie{{Name: "sessionid", Value: "test-login", Domain: ".tiktok.com", Path: "/"}}
	saveTestLogin(t, store, seeds)
	return store, seeds
}

func saveTestLogin(t *testing.T, store *tiktok.WebCookieStore, seeds []dy.Cookie) {
	t.Helper()
	client, err := tiktok.NewWithWebStore(store)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.SaveCookies(seeds); err != nil {
		t.Fatal(err)
	}
}

// Exercise the real JSON exchange, gate and storage without launching a browser.
type verifyPipe struct {
	bytes.Buffer
	replies bytes.Buffer
}

func (*verifyPipe) Close() error { return nil }

func (p *verifyPipe) reply(t *testing.T, value string, cookies []dy.Cookie, origins string) {
	t.Helper()
	out := map[string]any{"value": json.RawMessage(value), "cookies": cookies}
	if origins != "" {
		out["origins"] = json.RawMessage(origins)
	}
	if err := json.NewEncoder(&p.replies).Encode(out); err != nil {
		t.Fatal(err)
	}
}

func (p *verifyPipe) next(t *testing.T) request {
	t.Helper()
	var req request
	if err := json.Unmarshal(p.Next(p.Len()), &req); err != nil {
		t.Fatalf("expected exactly one worker request: %v", err)
	}
	return req
}

func verificationBrowser(t *testing.T, store *tiktok.WebCookieStore) (*Browser, *verifyPipe) {
	t.Helper()
	p := new(verifyPipe)
	w := &worker{cmd: &exec.Cmd{}, in: p, out: bufio.NewScanner(&p.replies)}
	b := &Browser{gate: make(chan struct{}, 1), worker: w, store: store}
	t.Cleanup(func() {
		b.worker = nil
		b.Close()
	})
	return b, p
}

func TestTikTokVerificationOpenComments(t *testing.T) {
	store, seeds := verificationStore(t)
	b, pipe := verificationBrowser(t, store)
	pipe.reply(t, `{"state":"waiting","reason":"ready"}`, seeds, testState)
	view, _, err := b.VerifyTikTok(t.Context(), "owner", tiktok.VerifyRequest{Action: "start"}, seeds)
	if err != nil {
		t.Fatal(err)
	}
	pipe.next(t)
	cmd := tiktok.VerifyRequest{Action: "open_comments", Lease: view.Lease, VideoID: "1234567890123456789", Author: "local_test"}
	if _, _, err := b.VerifyTikTok(t.Context(), "other", cmd, seeds); !errors.Is(err, tiktok.ErrVerificationExpired) {
		t.Fatalf("wrong owner: %v", err)
	}
	pipe.reply(t, `{"state":"waiting","reason":"comments_open"}`, seeds, testState)
	if result, _, err := b.VerifyTikTok(t.Context(), "owner", cmd, seeds); err != nil || result.Reason != "comments_open" {
		t.Fatalf("open: %+v, %v", result, err)
	}
	if req := pipe.next(t); req.Verify == nil || req.Verify.Lease != "" || req.Verify.VideoID != cmd.VideoID || req.Verify.Author != cmd.Author || req.URL != verifyURL {
		t.Fatal("unexpected browser command")
	}
	if _, _, err := b.VerifyTikTok(t.Context(), "owner", cmd, seeds); !errors.Is(err, tiktok.ErrVerificationInput) || pipe.Len() != 0 {
		t.Fatalf("replayed open: %v", err)
	}
}

func TestTikTokVerificationRoundTrip(t *testing.T) {
	store, seeds := verificationStore(t)
	b, pipe := verificationBrowser(t, store)
	ctx := t.Context()
	pipe.reply(t, challenge, seeds, testState)
	start := tiktok.VerifyRequest{Action: "start"}
	view, cookies, err := b.VerifyTikTok(ctx, "owner", start, seeds)
	if err != nil || len(view.Lease) != 64 || view.Frame != testFrame || view.State != "challenge" || cookies != nil {
		t.Fatalf("opening challenge: %+v, %v", view, err)
	}
	first := pipe.next(t)
	if first.URL != verifyURL || first.Verify == nil || first.Verify.Action != "start" || first.Scope == "" || first.Origins != nil {
		t.Fatal("unexpected initial verification request")
	}
	gesture := tiktok.VerifyRequest{Action: "gesture", Lease: view.Lease, Frame: view.Frame, Points: []tiktok.VerifyPoint{{X: .25, Y: .5}}}
	if _, _, err := b.VerifyTikTok(ctx, "other", start, seeds); !errors.Is(err, tiktok.ErrVerificationBusy) {
		t.Fatalf("other session took over verification: %v", err)
	}
	if _, _, err := b.VerifyTikTok(ctx, "other", gesture, seeds); !errors.Is(err, tiktok.ErrVerificationExpired) {
		t.Fatalf("other session reused a lease: %v", err)
	}
	if _, _, err := b.Eval(ctx, verifyURL, "test", false, seeds); !errors.Is(err, tiktok.ErrVerificationBusy) || pipe.Len() != 0 {
		t.Fatalf("busy TikTok page received a request: %v", err)
	}
	pipe.reply(t, "true", nil, "")
	if _, _, err := b.Eval(ctx, blankURL, "test", true, nil); err != nil {
		t.Fatal(err)
	}
	if req := pipe.next(t); req.Scope != "" || req.Origins != nil || req.Cookies != nil || req.Verify != nil {
		t.Fatal("unrelated page received TikTok data")
	}
	pipe.reply(t, `{"state":"waiting"}`, seeds, "")
	waiting, cookies, err := b.VerifyTikTok(ctx, "owner", gesture, seeds)
	if err != nil || waiting.State != "waiting" || waiting.Lease != view.Lease || waiting.Frame != "" || cookies != nil {
		t.Fatalf("gesture: %+v, %v", waiting, err)
	}
	req := pipe.next(t)
	if req.Verify == nil || req.Verify.Lease != "" || req.Verify.Frame != testFrame || len(req.Verify.Points) != 1 ||
		req.Scope != first.Scope || string(req.Origins) != testState || req.Script != "" {
		t.Fatal("gesture lost its target or forwarded the gateway lease")
	}
	if _, _, err := b.VerifyTikTok(ctx, "owner", gesture, seeds); !errors.Is(err, tiktok.ErrVerificationInput) || pipe.Len() != 0 {
		t.Fatalf("replayed frame accepted: %v", err)
	}

	updated := strings.Replace(testState, "saved", "verified", 1)
	renewed := append(seeds, dy.Cookie{Name: "msToken", Value: "renewed", Domain: ".tiktok.com", Path: "/"})
	pipe.reply(t, `{"state":"closed"}`, renewed, updated)
	finish := tiktok.VerifyRequest{Action: "finish", Lease: view.Lease}
	closed, cookies, err := b.VerifyTikTok(ctx, "owner", finish, seeds)
	if err != nil || closed != (tiktok.VerifyView{State: "closed"}) || len(cookies) != 2 || cookies[1].Value != "renewed" {
		t.Fatalf("finish did not return updated cookies: %v", err)
	}
	pipe.next(t)
	if _, _, err := b.VerifyTikTok(ctx, "owner", finish, seeds); !errors.Is(err, tiktok.ErrVerificationExpired) {
		t.Fatalf("finished lease still works: %v", err)
	}
	pipe.reply(t, "true", renewed, "")
	if _, _, err := b.Eval(ctx, verifyURL, "test", false, renewed); err != nil || string(pipe.next(t).Origins) != updated {
		t.Fatalf("ordinary request did not resume with new state: %v", err)
	}
}

func TestTikTokEvalRestoreAndAccountIsolation(t *testing.T) {
	store, seeds := verificationStore(t)
	b, pipe := verificationBrowser(t, store)
	eval := func(input, output []dy.Cookie, state string) request {
		t.Helper()
		pipe.reply(t, "true", output, state)
		val, _, err := b.Eval(t.Context(), verifyURL, "test", false, input)
		if err != nil || string(val) != "true" {
			t.Fatalf("eval: %v", err)
		}
		return pipe.next(t)
	}
	first := eval(seeds, seeds, testState)
	if first.Scope == "" || first.Origins != nil {
		t.Fatal("unexpected initial profile")
	}
	b, pipe = verificationBrowser(t, store)
	other := []dy.Cookie{{Name: "sessionid", Value: "other-login", Domain: ".tiktok.com", Path: "/"}}
	for _, output := range [][]dy.Cookie{nil, other, seeds} {
		req := eval(seeds, output, "[]")
		if req.Scope != first.Scope || string(req.Origins) != testState {
			t.Fatal("worker restart lost state or another login overwrote it")
		}
	}
	for _, state := range []string{`[{"origin":"https://www.tiktok.com","localStorage":[],"indexedDB":[]}]`, ""} {
		if req := eval(seeds, seeds, state); string(req.Origins) != testState {
			t.Fatal("empty checkpoint removed the previous profile")
		}
	}
	if req := eval(nil, nil, ""); req.Scope != "" || req.Origins != nil {
		t.Fatal("guest inherited authenticated state")
	}
	pipe.reply(t, challenge, seeds, testState)
	view, _, err := b.VerifyTikTok(t.Context(), "owner", tiktok.VerifyRequest{Action: "start"}, seeds)
	if err != nil {
		t.Fatal(err)
	}
	pipe.next(t)
	saveTestLogin(t, store, other)
	refresh := tiktok.VerifyRequest{Action: "refresh", Lease: view.Lease}
	if _, _, err := b.VerifyTikTok(t.Context(), "owner", refresh, other); !errors.Is(err, tiktok.ErrVerificationExpired) {
		t.Fatalf("verification survived an account switch: %v", err)
	}
	if _, _, err := b.Eval(t.Context(), verifyURL, "test", false, seeds); !errors.Is(err, tiktok.ErrCookieStore) || pipe.Len() != 0 {
		t.Fatalf("previous login still reached worker: %v", err)
	}
	if req := eval(other, other, ""); req.Scope == "" || req.Scope == first.Scope || req.Origins != nil {
		t.Fatal("new login inherited previous state")
	}
}

func TestTikTokFollowingReadRestrictedToStoredSession(t *testing.T) {
	store, seeds := verificationStore(t)
	b, pipe := verificationBrowser(t, store)
	for _, url := range []string{followingURL + "/", followingURL + "?page=1", followingURL + "#x", "https://www.tiktok.com/%66ollowing"} {
		if _, _, err := b.Eval(t.Context(), url, "test", false, seeds); !errors.Is(err, errTarget) {
			t.Fatalf("unexpected target accepted: %s: %v", url, err)
		}
	}
	if _, _, err := b.Eval(t.Context(), followingURL, "test", false, nil); !errors.Is(err, tiktok.ErrNeedLogin) {
		t.Fatalf("guest was able to open authenticated page: %v", err)
	}
	other := []dy.Cookie{{Name: "sessionid", Value: "other", Domain: ".tiktok.com", Path: "/"}}
	if _, _, err := b.Eval(t.Context(), followingURL, "test", false, other); !errors.Is(err, tiktok.ErrCookieStore) || pipe.Len() != 0 {
		t.Fatalf("unexpected session reached the worker: %v", err)
	}
	pipe.reply(t, "true", seeds, "")
	if _, _, err := b.Eval(t.Context(), followingURL, "test", false, seeds); err != nil {
		t.Fatal(err)
	}
	if req := pipe.next(t); req.URL != followingURL || req.Scope == "" || req.Verify != nil {
		t.Fatal("missing account scope for read-only following page")
	}
}

func TestTikTokWaitingReasonAndClosedSession(t *testing.T) {
	for _, reason := range []string{"loading", "login", "ready", "network", "limited"} {
		view, err := parseVerifyView(json.RawMessage(`{"state":"waiting","reason":"`+reason+`"}`), false)
		if err != nil || view.Reason != reason || view.HTTPStatus != 0 {
			t.Fatalf("reason %s: %+v, %v", reason, view, err)
		}
	}
	for _, raw := range []string{
		`{"state":"waiting","reason":"https://example.invalid"}`,
		`{"state":"waiting","reason":"ready","httpStatus":500}`,
		`{"state":"waiting","reason":"http_error","httpStatus":200}`,
		`{"state":"waiting","reason":"http_error","httpStatus":600}`,
		`{"state":"closed","reason":"login"}`,
	} {
		if _, err := parseVerifyView(json.RawMessage(raw), false); !errors.Is(err, errPage) {
			t.Fatalf("invalid status accepted: %s", raw)
		}
	}
	store, seeds := verificationStore(t)
	b, pipe := verificationBrowser(t, store)
	pipe.reply(t, `{"state":"waiting","reason":"http_error","httpStatus":429}`, seeds, "")
	view, _, err := b.VerifyTikTok(t.Context(), "owner", tiktok.VerifyRequest{Action: "start"}, seeds)
	if err != nil || view.Reason != "http_error" || view.HTTPStatus != 429 || view.Lease == "" {
		t.Fatalf("missing page error: %+v, %v", view, err)
	}
	pipe.next(t)
	pipe.reply(t, `{"state":"closed"}`, nil, "")
	refresh := tiktok.VerifyRequest{Action: "refresh", Lease: view.Lease}
	if _, _, err := b.VerifyTikTok(t.Context(), "owner", refresh, seeds); !errors.Is(err, tiktok.ErrVerificationExpired) || b.verification.token != "" {
		t.Fatalf("closed context did not expire verification: %v", err)
	}
}

func TestTikTokVerificationRelease(t *testing.T) {
	for _, action := range []string{"cancel", "timeout"} {
		t.Run(action, func(t *testing.T) {
			store, seeds := verificationStore(t)
			b, pipe := verificationBrowser(t, store)
			pipe.reply(t, `{"state":"waiting"}`, seeds, "")
			view, _, err := b.VerifyTikTok(t.Context(), "owner", tiktok.VerifyRequest{Action: "start"}, seeds)
			if err != nil {
				t.Fatal(err)
			}
			pipe.next(t)
			if action == "timeout" {
				b.verification.until = time.Now().Add(-time.Second)
			} else {
				pipe.reply(t, `{"state":"closed"}`, seeds, "")
				cancel := tiktok.VerifyRequest{Action: "cancel", Lease: view.Lease}
				if closed, cs, err := b.VerifyTikTok(t.Context(), "owner", cancel, seeds); err != nil || closed.State != "closed" || cs != nil {
					t.Fatalf("cancel: %v", err)
				}
				pipe.next(t)
			}
			pipe.reply(t, "true", seeds, "")
			if _, _, err := b.Eval(t.Context(), verifyURL, "test", false, seeds); err != nil {
				t.Fatal(err)
			}
			pipe.next(t)
			refresh := tiktok.VerifyRequest{Action: "refresh", Lease: view.Lease}
			if _, _, err := b.VerifyTikTok(t.Context(), "owner", refresh, seeds); !errors.Is(err, tiktok.ErrVerificationExpired) || pipe.Len() != 0 {
				t.Fatalf("released lease still works: %v", err)
			}
		})
	}
}
