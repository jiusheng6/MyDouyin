package sdk

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// TicketGuardMaterial holds the pure-software (REE) TicketGuard snapshot exported
// once from a logged-in App session. With these fields ClientData can be computed
// locally in pure Go for any URL path — no phone, emulator, Java or WebView needed.
type TicketGuardMaterial struct {
	// HMACKeyBase64 is the Base64-encoded 32-byte REE HMAC-SHA256 key.
	HMACKeyBase64 string `json:"hmac_key_b64"`
	// Ticket is the session token ("ticket=..." value, i.e. X-Tt-Token token).
	Ticket string `json:"ticket"`
	// TSSignRee is the server-issued ts_sign_ree proof ("ts.1....").
	TSSignRee string `json:"ts_sign_ree"`
	// StaticHeaders are companion headers from the official SDK bundle (e.g.
	// bd-ticket-guard-key-sign, token-tlb-tag, session-tlb-tag, sdk-version).
	// Headers each request sets itself (client-data, Cookie, X-Tt-Token,
	// User-Agent, the X-Gorgon family) are ignored here.
	StaticHeaders map[string]string `json:"static_headers,omitempty"`
}

// Clone returns a deep copy of m.
func (m *TicketGuardMaterial) Clone() *TicketGuardMaterial {
	if m == nil {
		return nil
	}
	cp := *m
	if m.StaticHeaders != nil {
		cp.StaticHeaders = maps.Clone(m.StaticHeaders)
	}
	return &cp
}

// ClientData computes the Base64-encoded REE client-data JSON for path (URL path
// only, e.g. "/aweme/v1/comment/publish/") at time now.
func (m *TicketGuardMaterial) ClientData(path string, now time.Time) (string, error) {
	if m == nil {
		return "", fmt.Errorf("%w: ticket guard material is nil", ErrInvalidOptions)
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(m.HMACKeyBase64))
	if err != nil || len(key) == 0 {
		return "", fmt.Errorf("%w: invalid ticket guard hmac key", ErrInvalidOptions)
	}
	if m.Ticket == "" || m.TSSignRee == "" || path == "" || !strings.HasPrefix(path, "/") || strings.Contains(path, "?") {
		return "", fmt.Errorf("%w: invalid ticket guard ticket, ts_sign_ree or path", ErrInvalidOptions)
	}
	ts := now.Unix()
	msg := "ticket=" + m.Ticket + "&path=" + path + "&timestamp=" + strconv.FormatInt(ts, 10)
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(msg))
	reqSignRee := base64.StdEncoding.EncodeToString(mac.Sum(nil))

	payload := struct {
		ReqContent string `json:"req_content"`
		Timestamp  int64  `json:"timestamp"`
		TSSign     string `json:"ts_sign"`
		TSSignRee  string `json:"ts_sign_ree"`
		ReqSign    string `json:"req_sign"`
		ReqSignRee string `json:"req_sign_ree"`
	}{
		ReqContent: "ticket,path,timestamp",
		Timestamp:  ts,
		TSSign:     "",
		TSSignRee:  m.TSSignRee,
		ReqSign:    "",
		ReqSignRee: reqSignRee,
	}
	jb, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(jb), nil
}

// Headers returns the full set of TicketGuard HTTP headers for path at time now.
// Cookie and X-Tt-Token are left to the session so refreshed tokens are honored.
func (m *TicketGuardMaterial) Headers(path string, now time.Time) (map[string]string, error) {
	cd, err := m.ClientData(path, now)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(m.StaticHeaders)+1)
	for k, v := range m.StaticHeaders {
		switch http.CanonicalHeaderKey(k) {
		case "Cookie", "X-Tt-Token", "Bd-Ticket-Guard-Client-Data", "Content-Type", "X-Ss-Stub",
			"User-Agent", "Accept-Encoding", "Host", "Content-Length":
			continue
		}
		if slices.ContainsFunc(signatureHeaders, func(h string) bool { return strings.EqualFold(h, k) }) {
			continue
		}
		out[k] = v
	}
	out["bd-ticket-guard-client-data"] = cd
	return out, nil
}

// SetTicketGuard installs pure-software TicketGuard signing material on the client.
func (c *Client) SetTicketGuard(m *TicketGuardMaterial) {
	c.sessionMu.Lock()
	defer c.sessionMu.Unlock()
	c.tgMaterial = m.Clone()
}

// TicketGuard returns a copy of the currently configured TicketGuard material, if any.
func (c *Client) TicketGuard() *TicketGuardMaterial {
	c.sessionMu.RLock()
	defer c.sessionMu.RUnlock()
	return c.tgMaterial.Clone()
}

// ticketGuardPost sends a signed form once with the TicketGuard headers of path.
// It never retries, so an ambiguous response cannot post twice.
func (c *Client) ticketGuardPost(ctx context.Context, path string, extraQuery [][2]string, form url.Values) ([]byte, error) {
	extra, err := c.ticketGuardHeadersFor(path)
	if err != nil {
		return nil, err
	}
	body := []byte(form.Encode())
	rawURL, headers, err := c.prepareSigned(ctx, http.MethodPost, c.detailOrigin, path, extraQuery, "application/x-www-form-urlencoded; charset=UTF-8", body)
	if err != nil {
		return nil, err
	}
	maps.Copy(headers, extra)
	return c.writeOnce(ctx, rawURL, path, headers, body)
}

func (c *Client) ticketGuardHeadersFor(path string) (map[string]string, error) {
	m := c.TicketGuard()
	if m == nil {
		return nil, fmt.Errorf("%w: TicketGuard material is required for this endpoint (call SetTicketGuard)", ErrInvalidOptions)
	}
	return m.Headers(path, c.now())
}

// AppCommentReq describes a pure-HTTP App comment publish request.
// Leave ReplyID empty for a top-level comment, or set it to the parent top-level
// comment ID for a reply (ReplyToReplyID for a nested reply to a reply).
type AppCommentReq struct {
	AwemeID        string
	Text           string
	ReplyID        string
	ReplyToReplyID string
}

// PublishCommentApp posts a comment via App endpoint POST /aweme/v1/comment/publish/
// using local pure-Go TicketGuard REE signing and pure-Go Gorgon signing, with no
// WebView and no automatic retries (never double-posts).
// It returns the server-assigned comment ID (cid) on success. An error matching
// ErrWriteUnconfirmed means the comment may have been posted.
func (c *Client) PublishCommentApp(ctx context.Context, req AppCommentReq) (string, error) {
	text := strings.TrimSpace(req.Text)
	if req.AwemeID == "" {
		return "", fmt.Errorf("%w: aweme_id is required", ErrInvalidOptions)
	}
	if text == "" {
		return "", fmt.Errorf("%w: comment text is empty", ErrInvalidOptions)
	}
	path := "/aweme/v1/comment/publish/"
	replyID := req.ReplyID
	if replyID == "" {
		replyID = "0"
	}
	replyToReplyID := req.ReplyToReplyID
	if replyToReplyID == "" {
		replyToReplyID = "0"
	}
	form := url.Values{
		"aweme_id":          {req.AwemeID},
		"text":              {text},
		"reply_id":          {replyID},
		"reply_to_reply_id": {replyToReplyID},
		"text_extra":        {"[]"},
		"channel_id":        {"0"},
		"action_type":       {"0"},
	}
	raw, err := c.ticketGuardPost(ctx, path, [][2]string{{"enter_from", "video_detail"}}, form)
	if err != nil {
		return "", err
	}
	if err := checkWriteStatus(raw, path); err != nil {
		return "", err
	}
	// json.Number reads an ID sent as a string or a number, with every digit.
	var out struct {
		CID     json.Number `json:"cid"`
		Comment struct {
			CID json.Number `json:"cid"`
		} `json:"comment"`
	}
	_ = json.Unmarshal(raw, &out)
	for _, id := range []json.Number{out.Comment.CID, out.CID} {
		if id != "" && id != "0" {
			return id.String(), nil
		}
	}
	return "", fmt.Errorf("%w: comment publish answered status_code=0 without a cid", ErrWriteUnconfirmed)
}

// DeleteCommentApp deletes a comment by ID via App endpoint POST /aweme/v1/comment/delete/
// (pure HTTP, local TicketGuard REE headers, no WebView).
func (c *Client) DeleteCommentApp(ctx context.Context, commentID string) error {
	if commentID == "" {
		return fmt.Errorf("%w: comment_id is required", ErrInvalidOptions)
	}
	path := "/aweme/v1/comment/delete/"
	form := url.Values{
		"cid":        {commentID},
		"channel_id": {"0"},
		"action":     {"1"},
		"scenario":   {"0"},
	}
	raw, err := c.ticketGuardPost(ctx, path, nil, form)
	if err != nil {
		return err
	}
	return checkWriteStatus(raw, path)
}
