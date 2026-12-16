package webbrowser

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"douyin/internal/dy"
	"douyin/internal/tiktok"
)

const verifyLifetime = 5 * time.Minute

// Only the private worker protocol includes the author from the cached card.
type workerVerification struct {
	tiktok.VerifyRequest
	Author string `json:"author,omitempty"`
}

// A lease belongs to one gateway session, one TikTok login and one
// interactive view. These values never go to the platform or to disk.
type verifyLease struct {
	owner, scope, token, frame string
	until                      time.Time
	openedComments             bool
}

func (b *Browser) expireVerification(scope string) {
	if b.verification.scope != scope || !time.Now().Before(b.verification.until) {
		b.verification = verifyLease{}
	}
}

// ForgetTikTok invalidates a live view on account replacement or logout.
// Existing media streams do not use this worker.
func (b *Browser) ForgetTikTok() {
	b.gate <- struct{}{}
	defer func() { <-b.gate }()
	b.stopWorker()
}

func (b *Browser) VerifyTikTok(ctx context.Context, owner string, input tiktok.VerifyRequest, seeds []dy.Cookie) (tiktok.VerifyView, []dy.Cookie, error) {
	var empty tiktok.VerifyView
	if !input.Valid() || owner == "" {
		return empty, nil, tiktok.ErrVerificationInput
	}
	if b.store == nil {
		return empty, nil, tiktok.ErrVerificationUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	select {
	case b.gate <- struct{}{}:
		defer func() { <-b.gate }()
	case <-ctx.Done():
		return empty, nil, ctx.Err()
	}
	if b.closed || ctx.Err() != nil {
		return empty, nil, errBrowser
	}
	scope, err := b.store.BrowserScope(seeds)
	if err != nil || scope == "" {
		return empty, nil, tiktok.ErrNeedLogin
	}
	b.expireVerification(scope)
	v := &b.verification
	start := input.Action == "start"
	closeView := input.Action == "cancel" || input.Action == "finish"
	if start {
		if v.token != "" && v.owner != owner {
			return empty, nil, tiktok.ErrVerificationBusy
		}
	} else if v.owner != owner || v.token != input.Lease {
		return empty, nil, tiktok.ErrVerificationExpired
	}
	if input.Action == "gesture" {
		if input.Frame != v.frame {
			return empty, nil, tiktok.ErrVerificationInput
		}
		// Consume a frame before an input is attempted. Never replay on timeout.
		v.frame = ""
	}
	if input.Action == "open_comments" {
		if v.frame != "" || v.openedComments || input.Author == "" {
			return empty, nil, tiktok.ErrVerificationInput
		}
		v.openedComments = true
	}
	input.Lease = ""
	command := workerVerification{VerifyRequest: input, Author: input.Author}
	reply, err := b.exchangeLocked(ctx, request{URL: "https://www.tiktok.com/explore", Scope: scope, Cookies: seeds, Verify: &command})
	if err != nil {
		*v = verifyLease{}
		return empty, nil, err
	}
	if closeView {
		*v = verifyLease{}
		b.scheduleIdle()
	}
	view, err := parseVerifyView(reply.Value, closeView)
	if err != nil {
		*v = verifyLease{}
		return empty, nil, err
	}
	if input.Action == "cancel" {
		return view, nil, nil
	}
	if closeView && reply.Cookies == nil {
		// A discarded view has no associated worker context to finish.
		return empty, nil, tiktok.ErrVerificationExpired
	}
	// Do not accept a guest page or switch accounts through an interactive
	// window. A changed login needs the ordinary explicit authorization flow.
	current, err := b.store.BrowserScope(reply.Cookies)
	if err != nil || current != scope {
		b.stopWorker()
		return empty, nil, tiktok.ErrNeedLogin
	}
	if input.Action == "finish" {
		return view, reply.Cookies, nil
	}
	if start {
		var token [32]byte
		rand.Read(token[:])
		*v = verifyLease{owner: owner, scope: scope, token: hex.EncodeToString(token[:]), until: time.Now().Add(verifyLifetime)}
		b.scheduleIdle()
	}
	if !time.Now().Before(v.until) {
		*v = verifyLease{}
		return empty, nil, tiktok.ErrVerificationExpired
	}
	v.frame = view.Frame
	view.Lease = v.token
	return view, nil, nil
}

// A browser reply can include storage and cookies outside value. Only the
// explicitly permitted fields and fixed status codes may cross the gateway.
func parseVerifyView(raw json.RawMessage, closing bool) (tiktok.VerifyView, error) {
	var view tiktok.VerifyView
	bad := func() (tiktok.VerifyView, error) { return tiktok.VerifyView{}, errPage }
	if json.Unmarshal(raw, &view) != nil || view.Lease != "" {
		return bad()
	}
	if view.State != "waiting" && (view.Reason != "" || view.HTTPStatus != 0) {
		return bad()
	}
	switch {
	case view.State == "closed":
		if view.Image != "" || view.Frame != "" {
			return bad()
		}
		if !closing {
			return tiktok.VerifyView{}, tiktok.ErrVerificationExpired
		}
	case !closing && view.State == "waiting":
		if view.Image != "" || view.Frame != "" {
			return bad()
		}
		switch view.Reason {
		case "", "loading", "ready", "login", "network", "limited", "comments_open", "comments_missing":
			if view.HTTPStatus != 0 {
				return bad()
			}
		case "http_error":
			if view.HTTPStatus < 400 || view.HTTPStatus > 599 {
				return bad()
			}
		default:
			return bad()
		}
	case !closing && view.State == "challenge":
		data, ok := strings.CutPrefix(view.Image, "data:image/jpeg;base64,")
		if !ok || len(data) > 2<<20 || len(view.Frame) != 32 {
			return bad()
		}
		if _, err := hex.DecodeString(view.Frame); err != nil {
			return bad()
		}
		img, err := base64.StdEncoding.DecodeString(data)
		if err != nil || len(img) < 4 || img[0] != 0xff || img[1] != 0xd8 || img[len(img)-2] != 0xff || img[len(img)-1] != 0xd9 {
			return bad()
		}
	default:
		return bad()
	}
	return view, nil
}
