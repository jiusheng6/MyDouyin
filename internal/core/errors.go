package core

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"douyin/internal/live/pandalive"
	"douyin/internal/media"
)

// Actions an error asks of the TV (contract §4).
const (
	ActionNone      = "none"
	ActionLogin     = "login"
	ActionProxy     = "proxy"
	ActionCompanion = "companion"
	ActionRetry     = "retry"
)

// Error is what the API answers when it fails: the envelope's code, message
// and action, and its HTTP status.
type Error struct {
	Admission *pandalive.Admission `json:"admission,omitempty"`
	Status    int                  `json:"-"`
	Code      string               `json:"code"`
	Message   string               `json:"message"`
	Action    string               `json:"action"`
	// Verify is set with code need_verify: a verification the app can show
	// on this device. Clients without it fall back to Action (#761).
	Verify *VerifyChallenge `json:"verify,omitempty"`
	// Filters is what a feed can be asked for instead: 片库's sites when the
	// one asked for is dead (#1988).
	Filters []FilterGroup `json:"filters,omitempty"`
}

// VerifyChallenge is a read the platform held back for its verification.
// The app shows PageURL, fetches ProbeURL from it with the page's cookies
// until the answer is no longer held back (the platform's scripts bring up
// the captcha meanwhile), then calls POST /api/v1/auth/{mode}/verified and
// retries what failed. ProbeHeaders, if any, go with the fetch from a page
// that has no signing keys of its own (#1520).
type VerifyChallenge struct {
	PageURL      string            `json:"pageUrl"`
	ProbeURL     string            `json:"probeUrl"`
	ProbeHeaders map[string]string `json:"probeHeaders,omitempty"`
	// Unsigned: PageURL would show no captcha, as the login came from another
	// device without its signing keys. The app has the user sign in on this
	// device instead, then retries (#1704).
	Unsigned bool `json:"unsigned,omitempty"`
}

func (e *Error) Error() string { return e.Message }

func errBadRequest(msg string) *Error {
	return &Error{Status: http.StatusBadRequest, Code: "bad_request", Message: msg, Action: ActionNone}
}

func errNotFound(msg string) *Error {
	return &Error{Status: http.StatusNotFound, Code: "not_found", Message: msg, Action: ActionNone}
}

// ErrUnsupported is what a mode answers for what it does not have.
func ErrUnsupported(msg string) *Error {
	return &Error{Status: http.StatusNotImplemented, Code: "unsupported", Message: msg, Action: ActionNone}
}

// ErrNeedLogin asks the TV to sign in to the mode.
func ErrNeedLogin(msg string) *Error {
	return &Error{Status: http.StatusUnauthorized, Code: "need_login", Message: msg, Action: ActionLogin}
}

// ErrNeedProxy asks the TV for an overseas proxy.
func ErrNeedProxy(msg string) *Error {
	return &Error{Status: http.StatusBadGateway, Code: "need_proxy", Message: msg, Action: ActionProxy}
}

// ErrNeedCompanion says the work needs a paired desktop companion or the
// TV's own WebView, and neither is there.
func ErrNeedCompanion(msg string) *Error {
	return &Error{Status: http.StatusServiceUnavailable, Code: "need_companion", Message: msg, Action: ActionCompanion}
}

// ErrUpstream wraps a site's failure: worth a retry.
func ErrUpstream(err error) *Error {
	return &Error{Status: http.StatusBadGateway, Code: "upstream", Message: err.Error(), Action: ActionRetry}
}

// errNotPlayable says what the device's player cannot take of a stream
// (media.ErrNeedsExternalPlayer), as an MKV's DTS on iOS: no retry helps (#1703).
func errNotPlayable(err error) *Error {
	reason := strings.TrimPrefix(err.Error(), media.ErrNeedsExternalPlayer.Error()+": ")
	if codec, ok := strings.CutPrefix(reason, "MKV audio is "); ok {
		reason = "声音格式是 " + codec
	}
	return ErrUnsupported("这台设备的播放器暂不支持此片源（" + reason + "），请换一条线路，或到电脑端用外部播放器观看")
}

// asError turns any error into the envelope: an *Error as it is, a timeout
// as a retry, anything else as an upstream failure.
func asError(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &Error{Status: http.StatusGatewayTimeout, Code: "timeout", Message: "请求超时", Action: ActionRetry}
	}
	return ErrUpstream(err)
}
