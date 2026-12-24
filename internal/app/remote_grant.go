package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"douyin/internal/core"
	"douyin/internal/tiktok"

	"github.com/egoist/mygo"
)

type grantStatus uint8

const (
	grantUnknown grantStatus = iota // The server may have applied a POST.
	grantRejected
	grantOK
)

type grantRequest func(method, path string, body io.Reader, out any) grantStatus

// Only the isolated app window can supply the server session. Authenticate
// the exact destination before opening either platform's local login.
func withRemoteGrant(ctx context.Context, transport http.RoundTripper, origin string, gateway []mygo.Cookie, transfer func(grantRequest) string) string {
	u, err := url.Parse(origin)
	if err != nil || origin == "" || remoteOrigin(origin) != origin || len(gateway) != 1 || !validGatewayCookie(gateway[0], u.Hostname()) || ctx.Err() != nil {
		return remoteSignInFirst
	}
	token := &http.Cookie{Name: remoteGatewayCookie, Value: gateway[0].Value}
	client := remoteClient(transport)
	// Profile verification can take longer than a feed request. The
	// caller's context still limits the entire grant, including preflight.
	client.Timeout = 50 * time.Second
	defer client.CloseIdleConnections()
	// Keep all server responses private. Only return fixed, non-sensitive
	// messages, including for malformed responses, errors and redirects.
	request := func(method, path string, body io.Reader, out any) grantStatus {
		req, err := http.NewRequestWithContext(ctx, method, origin+path, body)
		if err != nil {
			return grantRejected
		}
		req.GetBody = nil // even a transport must not replay a grant
		req.AddCookie(token)
		req.Header.Set("Origin", origin)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := client.Do(req)
		if err != nil {
			return grantUnknown
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 300 && resp.StatusCode < 500 && resp.StatusCode != http.StatusRequestTimeout {
			return grantRejected
		}
		if resp.StatusCode != http.StatusOK {
			return grantUnknown
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, (64<<10)+1))
		defer clear(b)
		if err != nil || len(b) > 64<<10 || json.Unmarshal(b, out) != nil {
			return grantUnknown
		}
		return grantOK
	}
	var session struct{ Protected bool }
	if request(http.MethodGet, "/session", nil, &session) != grantOK || !session.Protected || ctx.Err() != nil {
		return remoteSignInFirst
	}
	return transfer(request)
}

const (
	remotePandaAPI  = "/api/v1/auth/live/pandalive"
	remoteStatusAPI = "/api/v1/auth/status"
)

type pandaAuthState struct {
	Configured, SignedIn bool
	Account              string
}

type ttAuthStatus struct {
	Modes        map[core.Mode]core.AuthState
	TikTokSealed bool
}

// A grant is issued on the UI thread for exactly one button click. The
// worker records successful preflight before opening the local credential.
type remoteGrant struct {
	origin   string
	target   remoteTarget
	verified bool
}

func (r *remoteDesktop) appliedOrigin() string {
	if origin := r.options.origin(); origin != "" && origin == remoteOrigin(r.draft) {
		return origin
	}
	return ""
}

// A saved origin only skips the review step. Neither opening settings nor
// pairing calls this function. A confirmation is bound to both site and row.
func (r *remoteDesktop) grantClick(target remoteTarget, confirm bool) (remoteGrant, bool) {
	origin := r.appliedOrigin()
	matches := r.confirm == target && r.confirmOrigin == origin
	r.confirm, r.confirmOrigin = "", ""
	if origin == "" || r.busy || r.win != nil || (target != remotePanda && target != remoteTikTok) {
		return remoteGrant{}, false
	}
	if confirm {
		if !matches {
			return remoteGrant{}, false
		}
	} else if r.options.TrustedOrigin != origin {
		r.confirm, r.confirmOrigin = target, origin
		return remoteGrant{}, false
	}
	return remoteGrant{origin: origin, target: target}, true
}

func (a *app) revokeRemoteTrust() {
	r := &a.remote
	r.confirm, r.confirmOrigin = "", ""
	if r.options.TrustedOrigin != "" {
		r.options.TrustedOrigin = ""
		a.saveSettings()
		a.toast = "已撤回本机同步信任，下次同步需重新确认"
	}
}

func (a *app) authorizeRemote(target remoteTarget, confirm bool) {
	r := &a.remote
	grant, ok := r.grantClick(target, confirm)
	if !ok || a.quitting {
		return
	}
	dir := a.liveDir()
	if target == remotePanda && (dir == "" || !pandaLoginStorageAvailable()) {
		r.pandaStatus, a.toast = remotePandaLocal, remotePandaLocal
		return
	}
	if a.win == nil {
		return
	}
	store := remoteSession(grant.origin).Cookies
	ctx, cancel := context.WithTimeout(context.Background(), 55*time.Second)
	gen := r.generation
	r.invalidateAccounts()
	r.cancel, r.busy = cancel, true
	if target == remotePanda {
		r.pandaStatus = "正在授权 PandaLive…"
	} else {
		r.ttStatus = "正在授权 TikTok…"
	}
	go func() {
		defer cancel()
		msg := remoteSignInFirst
		if gateway, ok := remotePairCookie(store, grant.origin); ok && ctx.Err() == nil {
			if target == remotePanda {
				msg = grant.pandaTransfer(ctx, nil, []mygo.Cookie{gateway}, func() ([]*http.Cookie, error) {
					return loadPandaLogin(filepath.Join(dir, "pandalive-login.dpapi"))
				})
			} else {
				msg = grant.tiktokTransfer(ctx, nil, []mygo.Cookie{gateway}, tiktok.ExportPersistedCookiesJSON)
			}
		}
		a.post(func() { a.finishRemoteGrant(gen, grant, msg) })
	}()
}

func (a *app) finishRemoteGrant(gen uint64, grant remoteGrant, msg string) {
	r := &a.remote
	if r.generation != gen {
		return
	}
	r.cancel, r.busy = nil, false
	if a.quitting || grant.origin == "" || r.appliedOrigin() != grant.origin {
		return
	}
	if grant.verified && r.options.TrustedOrigin != grant.origin {
		r.options.TrustedOrigin = grant.origin
		a.saveSettings()
	}
	a.toast = msg
	if grant.target == remotePanda {
		r.pandaStatus = msg
		if msg == remotePandaDone && a.ml != nil && a.remoteEnabled(remotePanda) {
			a.configureNativeRemote()
			a.applyPandaRoute(a.ml, true)
		}
	} else {
		r.ttStatus = msg
		if msg == ttGrantDone || msg == ttGrantPending {
			if _, ok := a.tt.(*serverTT); ok {
				a.applyRemoteVideoSettings(false, true)
			}
		}
	}
}

type remoteAccount struct {
	known, signedIn, pending bool
	summary                  string
}

type remoteAccounts struct {
	panda, tt remoteAccount
	cancel    context.CancelFunc
}

// Never display server-provided URLs, control characters or a full handle.
func maskedRemoteAccount(name string) string {
	name = strings.Trim(name, " ")
	if len(name) > 128 || strings.ContainsAny(name, ":/\\@.") {
		return ""
	}
	for _, c := range name {
		if !unicode.IsLetter(c) && !unicode.IsDigit(c) && !strings.ContainsRune("_- ", c) {
			return ""
		}
	}
	chars := []rune(name)
	if len(chars) < 2 {
		return ""
	}
	return string(chars[0]) + "•••"
}

func remoteAccountState(signedIn bool, account string) remoteAccount {
	return remoteAccount{
		known:    true,
		signedIn: signedIn,
		pending:  signedIn && strings.TrimSpace(account) == "",
		summary:  maskedRemoteAccount(account),
	}
}

// This read-only path can run before sync consent. It uses the device
// session exclusively, even if both players are using their local routes.
func readRemoteStatus(ctx context.Context, transport http.RoundTripper, origin string, gateway mygo.Cookie) (panda, tt remoteAccount) {
	withRemoteGrant(ctx, transport, origin, []mygo.Cookie{gateway}, func(request grantRequest) string {
		// Missing or null signedIn is an unknown state, not a revocation.
		type profile struct {
			SignedIn *bool
			Account  string
		}
		var live profile
		if request(http.MethodGet, remotePandaAPI, nil, &live) == grantOK && live.SignedIn != nil {
			panda = remoteAccountState(*live.SignedIn, live.Account)
		}
		var video struct{ Modes map[core.Mode]profile }
		if request(http.MethodGet, remoteStatusAPI, nil, &video) == grantOK {
			if st := video.Modes[core.ModeTikTok]; st.SignedIn != nil {
				tt = remoteAccountState(*st.SignedIn, st.Account)
			}
		}
		return ""
	})
	return panda, tt
}

func (r *remoteDesktop) invalidateAccounts() {
	if r.accounts != nil && r.accounts.cancel != nil {
		r.accounts.cancel()
	}
	r.accounts = nil
}

func (a *app) readRemoteAccounts(origin string) {
	r := &a.remote
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	probe := &remoteAccounts{cancel: cancel}
	r.accounts = probe
	store := remoteSession(origin).Cookies
	go func() {
		defer cancel()
		var panda, tt remoteAccount
		if g, ok := remotePairCookie(store, origin); ok {
			panda, tt = readRemoteStatus(ctx, nil, origin, g)
		}
		a.post(func() { r.finishAccountRead(origin, probe, panda, tt) })
	}()
}

func (r *remoteDesktop) finishAccountRead(origin string, probe *remoteAccounts, panda, tt remoteAccount) {
	if r.accounts != probe || r.appliedOrigin() != origin || r.win != nil {
		return
	}
	probe.panda, probe.tt, probe.cancel = panda, tt, nil
	// Replace a previous success message with fresh server state, including
	// revocation on another device. A lost receipt still needs review.
	if r.pandaStatus == remotePandaDone {
		r.pandaStatus = ""
	}
	if r.ttStatus == ttGrantDone || r.ttStatus == ttGrantPending && tt.known {
		r.ttStatus = ""
	}
}
