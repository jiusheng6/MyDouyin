package sdk

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/margbug01/opendy/internal/protocol/register"
	"github.com/margbug01/opendy/sdk/model"
)

// Pure-Go protobuf + HTTP client for Douyin App native IM over HTTPS
// (imapi.snssdk.com). The inbox read (cmd=2043) uses the web client's envelope
// (biz="douyin_web", access="web_sdk", no token). Sending text (cmd=100) uses the
// App's native one (biz="douyin", access="douyin_main", auth_type=4, field 4
// token = App X-Tt-Token), in a single attempt.

const (
	imGatewayOrigin   = "https://imapi.snssdk.com"
	imPathInboxInit   = "/v1/message/get_message_by_init"
	imPathMessageSend = "/v1/message/send"
	imCmdInboxInit    = 2043
	imCmdSendMessage  = 100
	imAppAccess       = "douyin_main"
	imAppBiz          = "douyin"
	imAppSDKVersion   = "1.1.3"
	imAppVersionCode  = "410701"
)

type imPb []byte

func (b imPb) varint(v uint64) imPb {
	for v >= 0x80 {
		b = append(b, byte(v)|0x80)
		v >>= 7
	}
	return append(b, byte(v))
}

func (b imPb) uint(field int, v uint64) imPb { return b.varint(uint64(field) << 3).varint(v) }

func (b imPb) bytes(field int, v []byte) imPb {
	return append(b.varint(uint64(field)<<3|2).varint(uint64(len(v))), v...)
}

func (b imPb) str(field int, v string) imPb { return b.bytes(field, []byte(v)) }

type imField struct {
	n   int
	wt  uint8
	v   uint64
	raw []byte
}

func imUvarint(b []byte, i *int) (uint64, bool) {
	var x uint64
	var s uint
	for *i < len(b) && s < 64 {
		c := b[*i]
		*i++
		x |= uint64(c&0x7f) << s
		if c&0x80 == 0 {
			return x, true
		}
		s += 7
	}
	return 0, false
}

// errIMUnreadable is an answer that cannot be decoded.
var errIMUnreadable = errors.New("im: unreadable reply")

func imDecodeFields(b []byte) ([]imField, error) {
	var out []imField
	i := 0
	for i < len(b) {
		k, ok := imUvarint(b, &i)
		if !ok || k>>3 == 0 {
			return nil, fmt.Errorf("%w: invalid field key", errIMUnreadable)
		}
		f := imField{n: int(k >> 3), wt: uint8(k & 7)}
		switch f.wt {
		case 0:
			v, ok := imUvarint(b, &i)
			if !ok {
				return nil, fmt.Errorf("%w: truncated varint", errIMUnreadable)
			}
			f.v = v
		case 1:
			if i+8 > len(b) {
				return nil, fmt.Errorf("%w: truncated field", errIMUnreadable)
			}
			f.raw = b[i : i+8]
			i += 8
		case 2:
			l, ok := imUvarint(b, &i)
			if !ok || l > uint64(len(b)-i) {
				return nil, fmt.Errorf("%w: invalid length", errIMUnreadable)
			}
			f.raw = b[i : i+int(l)]
			i += int(l)
		case 5:
			if i+4 > len(b) {
				return nil, fmt.Errorf("%w: truncated field", errIMUnreadable)
			}
			f.raw = b[i : i+4]
			i += 4
		default:
			return nil, fmt.Errorf("%w: wire type %d", errIMUnreadable, f.wt)
		}
		out = append(out, f)
	}
	return out, nil
}

func imKV(key, val string) imPb {
	return imPb(nil).str(1, key).str(2, val)
}

func newUUIDv4() string {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		n := time.Now().UnixNano()
		return fmt.Sprintf("%x-%x-%x-%x-%x", uint32(n), uint16(n>>32), uint16(n>>48)|0x4000, uint16(n>>16)|0x8000, uint32(n))
	}
	id[6] = (id[6] & 0x0f) | 0x40
	id[8] = (id[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[0:4], id[4:6], id[6:8], id[8:10], id[10:])
}

// IMConversation is one Douyin IM conversation usable for sending messages.
type IMConversation struct {
	ID        string
	ShortID   uint64
	Ticket    string
	InboxType uint64
	Group     bool
	// ParticipantSecUIDs holds the sec_uid list of participants (for locating a
	// 1:1 chat with a specific user's sec_uid).
	ParticipantSecUIDs []string
}

// IMSentMessage is the receipt of a sent direct message.
type IMSentMessage struct {
	ServerID    uint64
	ClientMsgID string
}

// imIdentity is who an IM request comes from: the session's own device, or the
// anonymous one where the session names none.
type imIdentity struct {
	sess         model.Session
	cookie       string
	ua, deviceID string
}

func (c *Client) imIdentity(ctx context.Context) (imIdentity, error) {
	p, err := c.ensureProfile(ctx)
	if err != nil {
		return imIdentity{}, err
	}
	sess := c.Session()
	return imIdentity{
		sess:     sess,
		cookie:   buildCookieHeader(p, sess),
		ua:       cmp.Or(sess.UserAgent, register.UserAgent(c.deviceOf(p))),
		deviceID: cmp.Or(sess.DeviceID, p.DeviceID),
	}, nil
}

func (id imIdentity) headers() map[string]string {
	headers := map[string]string{
		"Content-Type":    "application/x-protobuf",
		"Accept":          "application/x-protobuf",
		"Accept-Encoding": "gzip",
		"User-Agent":      id.ua,
	}
	if id.cookie != "" {
		headers["Cookie"] = id.cookie
	}
	if id.sess.XTtToken != "" {
		headers["X-Tt-Token"] = id.sess.XTtToken
	}
	return headers
}

func buildIMEnvelope(cmd, bodyField int, seq uint64, inboxType uint64, body imPb, sdkVer, token, platform, versionCode, said, sdid, appName, ua, biz, access string, authType uint64) imPb {
	r := imPb(nil).uint(1, uint64(cmd)).uint(2, seq).str(3, sdkVer).str(4, token).uint(5, 3).uint(6, inboxType)
	r = r.str(7, "0d50935:feat/pc-im-group")
	r = r.bytes(8, imPb(nil).bytes(bodyField, body)).str(9, "0").str(11, platform).str(14, versionCode)
	kvs := [][2]string{
		{"session_aid", said}, {"session_did", sdid}, {"app_name", appName}, {"priority_region", "cn"}, {"user_agent", ua},
	}
	for _, kv := range kvs {
		r = r.bytes(15, imKV(kv[0], kv[1]))
	}
	r = r.uint(18, authType).str(21, biz).str(22, access)
	return r
}

// FetchIMConversations fetches one page of IM inbox conversations via pure HTTP
// (cmd=2043). It returns the conversations, next cursor, whether more pages
// exist, and an error.
func (c *Client) FetchIMConversations(ctx context.Context, cursor uint64) ([]IMConversation, uint64, bool, error) {
	body := imPb(nil)
	if cursor != 0 {
		body = body.uint(1, cursor)
	}
	id, err := c.imIdentity(ctx)
	if err != nil {
		return nil, 0, false, err
	}
	// The inbox answers the web client's envelope. Only sends need the App's.
	env := buildIMEnvelope(imCmdInboxInit, imCmdInboxInit, uint64(c.now().UnixMilli()%1000000), 1, body,
		"0.1.8", "", "douyin_pc", "360000", "1128", id.deviceID, "aweme", id.ua, "douyin_web", "web_sdk", 4)

	raw, _, err := c.doOnce(ctx, http.MethodPost, imGatewayOrigin+imPathInboxInit, imPathInboxInit, id.headers(), env)
	if err != nil {
		return nil, 0, false, err
	}
	return parseIMInboxPage(raw)
}

// imReply returns the body of cmd in a gateway answer. ok is false when the
// gateway accepted the request but sent no such body.
func imReply(raw []byte, path string, cmd int) (body []byte, ok bool, err error) {
	if trimmed := bytes.TrimSpace(raw); len(trimmed) > 0 && trimmed[0] == '{' {
		return nil, false, imReceiptError(string(trimmed), path, nil)
	}
	fs, err := imDecodeFields(raw)
	if err != nil {
		return nil, false, err
	}
	var status uint64
	var msg string
	var wrap []byte
	for _, f := range fs {
		switch f.n {
		case 3:
			status = f.v
		case 4:
			msg = string(f.raw)
		case 6:
			wrap = f.raw
		}
	}
	if status != 0 {
		refused := &APIError{HTTPStatus: http.StatusOK, StatusCode: int32(status), StatusMsg: msg, Path: path}
		if status != 8 && strings.HasPrefix(strings.TrimSpace(msg), "{") {
			refused.StatusMsg = ""
			return nil, false, imReceiptError(msg, path, refused)
		}
		return nil, false, refused
	}
	inner, err := imDecodeFields(wrap)
	if err != nil {
		return nil, false, err
	}
	for _, f := range inner {
		if f.n == cmd && f.wt == 2 {
			return f.raw, true, nil
		}
	}
	return nil, false, nil
}

// imReceiptError reads the gateway's JSON check of a request, or its plain text.
// It returns fallback when the check itself refuses nothing.
func imReceiptError(raw, path string, fallback error) error {
	raw = strings.TrimSpace(raw)
	switch {
	case raw == "":
		return fallback
	case raw[0] == '[' || raw[0] == '<':
		return fmt.Errorf("%w: %s", errIMUnreadable, path)
	case raw[0] != '{':
		return fmt.Errorf("opendy: %s (path=%s)", raw, path)
	}
	var check struct {
		Code     *int32          `json:"status_code"`
		RawCode  int             `json:"raw_check_code"`
		Msg      json.RawMessage `json:"status_msg"`
		Tips     string          `json:"tips"`
		Decision json.RawMessage `json:"decision_conf"`
		Passport json.RawMessage `json:"identity_verification_decision"`
	}
	if err := json.Unmarshal([]byte(raw), &check); err != nil {
		return fmt.Errorf("%w: %s: %v", errIMUnreadable, path, err)
	}
	var code int32
	if check.Code != nil {
		code = *check.Code
	}
	if code == 8 {
		return &APIError{HTTPStatus: http.StatusOK, StatusCode: code, Path: path}
	}
	if imHasDecision(check.Passport) || imHasDecision(check.Decision) {
		return &APIError{HTTPStatus: http.StatusOK, StatusCode: 10000, StatusMsg: "verify required", Path: path}
	}
	// 0 means the receiver sees the message and 1 that only the sender does, even
	// when the receipt includes a server message ID.
	if check.RawCode == 1 {
		fallback = ErrMessageSelfVisible
	} else if check.RawCode != 0 && fallback == nil {
		fallback = fmt.Errorf("%w: raw_check_code=%d", ErrWriteUnconfirmed, check.RawCode)
	}
	tip := cmp.Or(imTipText(check.Msg), strings.TrimSpace(check.Tips))
	switch {
	case check.Code != nil && (code == 0 || code == 8101 || code == 7174): // delivered all the same
		return fallback
	case check.Code != nil:
		return &APIError{HTTPStatus: http.StatusOK, StatusCode: code, StatusMsg: tip, Path: path}
	case tip != "":
		return fmt.Errorf("opendy: %s (path=%s)", tip, path)
	}
	return fallback
}

// imHasDecision reports whether a check asks for a verification. The decision is
// an object, or one encoded as a string.
func imHasDecision(raw json.RawMessage) bool {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		s = string(raw)
	}
	switch strings.TrimSpace(s) {
	case "", "null", "{}", "[]", "false", "0":
		return false
	}
	return true
}

// imTipText reads status_msg, a string or a message with {{key}} placeholders.
func imTipText(raw json.RawMessage) string {
	var msg string
	if json.Unmarshal(raw, &msg) == nil {
		return strings.TrimSpace(msg)
	}
	var detail struct {
		Content struct {
			Tips     string `json:"tips"`
			Template []struct {
				Key  any    `json:"key"`
				Name string `json:"name"`
			} `json:"template"`
		} `json:"msg_content"`
	}
	_ = json.Unmarshal(raw, &detail)
	msg = detail.Content.Tips
	for _, t := range detail.Content.Template {
		msg = strings.ReplaceAll(msg, "{{"+fmt.Sprint(t.Key)+"}}", t.Name)
	}
	return strings.TrimSpace(msg)
}

func parseIMInboxPage(raw []byte) ([]IMConversation, uint64, bool, error) {
	body, ok, err := imReply(raw, imPathInboxInit, imCmdInboxInit)
	if err != nil {
		return nil, 0, false, fmt.Errorf("im inbox: %w", err)
	}
	if !ok {
		return nil, 0, false, errors.New("im inbox: missing cmd body in response")
	}
	fs, err := imDecodeFields(body)
	if err != nil {
		return nil, 0, false, fmt.Errorf("im inbox: %w", err)
	}
	var out []IMConversation
	var nextCursor uint64
	var hasMore bool
	for _, f := range fs {
		switch f.n {
		case 2:
			hasMore = f.v != 0
		case 3:
			nextCursor = f.v
		case 1:
			ch, ok, err := parseIMConversation(f.raw)
			if err != nil {
				return nil, 0, false, fmt.Errorf("im inbox: conversation: %w", err)
			}
			if ok {
				out = append(out, ch)
			}
		}
	}
	return out, nextCursor, hasMore, nil
}

// parseIMConversation reads a conversation's info (1): ID (1), short ID (2), type
// (3), 2 for a group, ticket (4), participants (6), whether the user is in it (8)
// and inbox type (9). ok is false for one without an ID and a group the user left.
func parseIMConversation(b []byte) (ch IMConversation, ok bool, err error) {
	parts, err := imDecodeFields(b)
	if err != nil {
		return ch, false, err
	}
	var member bool
	for _, p := range parts {
		if p.n != 1 || p.wt != 2 {
			continue
		}
		info, err := imDecodeFields(p.raw)
		if err != nil {
			return ch, false, err
		}
		for _, x := range info {
			switch x.n {
			case 1:
				ch.ID = string(x.raw)
			case 2:
				ch.ShortID = x.v
			case 3:
				ch.Group = x.v == 2
			case 4:
				ch.Ticket = string(x.raw)
			case 6:
				secs, err := imParticipantSecUIDs(x.raw)
				if err != nil {
					return ch, false, err
				}
				ch.ParticipantSecUIDs = append(ch.ParticipantSecUIDs, secs...)
			case 8:
				member = x.v != 0
			case 9:
				ch.InboxType = x.v
			}
		}
	}
	return ch, ch.ID != "" && (!ch.Group || member), nil
}

// imParticipantSecUIDs reads participants (1), each with a uid (1) and sec_uid (5).
func imParticipantSecUIDs(b []byte) ([]string, error) {
	people, err := imDecodeFields(b)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, who := range people {
		if who.n != 1 {
			continue
		}
		fs, err := imDecodeFields(who.raw)
		if err != nil {
			return nil, err
		}
		for _, w := range fs {
			if w.n == 5 && len(w.raw) > 0 {
				out = append(out, string(w.raw))
			}
		}
	}
	return out, nil
}

// SendDirectMessageApp sends one plain-text DM via pure HTTP Protobuf to App's
// native IM gateway (imapi.snssdk.com/v1/message/send) with no WebView and no
// TicketGuard requirement (verified with App native access="douyin_main").
// conv must carry a real conversation ID, ShortID and Ticket (e.g. from
// FetchIMConversations). Never retried automatically so a message is not sent twice.
// An error matching ErrWriteUnconfirmed means the message may have been sent, and
// ErrMessageSelfVisible that the other side did not get it.
func (c *Client) SendDirectMessageApp(ctx context.Context, conv IMConversation, text string) (*IMSentMessage, error) {
	text = strings.TrimSpace(text)
	if conv.ID == "" || conv.ShortID == 0 {
		return nil, fmt.Errorf("%w: conversation id and short_id are required", ErrInvalidOptions)
	}
	if text == "" {
		return nil, fmt.Errorf("%w: message text is empty", ErrInvalidOptions)
	}
	if c.Session().XTtToken == "" {
		return nil, fmt.Errorf("%w: session XTtToken is required for App IM auth", ErrInvalidOptions)
	}
	id, err := c.imIdentity(ctx)
	if err != nil {
		return nil, err
	}

	nowMs := c.now().UnixMilli()
	clientMsgID := newUUIDv4()
	content, err := json.Marshal(struct {
		AweType       int      `json:"aweType"`
		Type          int      `json:"type"`
		RichTextInfos []string `json:"richTextInfos"`
		Text          string   `json:"text"`
	}{AweType: 700, Type: 0, RichTextInfos: []string{}, Text: text})
	if err != nil {
		return nil, err
	}

	convType := uint64(1)
	if conv.Group {
		convType = 2
	}
	msg := imPb(nil).str(1, conv.ID).uint(2, convType).uint(3, conv.ShortID).bytes(4, content)
	for _, kv := range [][2]string{
		{"s:mentioned_users", ""},
		{"s:client_message_id", clientMsgID},
		{"s:stime", strconv.FormatInt(nowMs, 10)},
	} {
		msg = msg.bytes(5, imKV(kv[0], kv[1]))
	}
	msg = msg.uint(6, 7)
	if conv.Ticket != "" {
		msg = msg.str(7, conv.Ticket)
	}
	msg = msg.str(8, clientMsgID)

	env := buildIMEnvelope(imCmdSendMessage, imCmdSendMessage, uint64(nowMs%1000000), 0, msg,
		imAppSDKVersion, id.sess.XTtToken, "android", imAppVersionCode, "1128", id.deviceID, "aweme", id.ua,
		imAppBiz, imAppAccess, 4)

	raw, err := c.writeOnce(ctx, imGatewayOrigin+imPathMessageSend, imPathMessageSend, id.headers(), env)
	if err != nil {
		return nil, err
	}
	serverID, err := parseIMSendResponse(raw)
	if err != nil {
		return nil, err
	}
	return &IMSentMessage{ServerID: serverID, ClientMsgID: clientMsgID}, nil
}

func parseIMSendResponse(raw []byte) (uint64, error) {
	ack, ok, err := imReply(raw, imPathMessageSend, imCmdSendMessage)
	if err != nil {
		return 0, imSendError(err)
	}
	if !ok {
		return 0, fmt.Errorf("im send: %w: response missing SendMessageResponseBody", ErrWriteUnconfirmed)
	}
	fs, err := imDecodeFields(ack)
	if err != nil {
		return 0, imSendError(err)
	}
	var serverID, state uint64
	var check string
	for _, f := range fs {
		switch f.n {
		case 1:
			serverID = f.v
		case 3:
			state = f.v
		case 6:
			check = string(f.raw)
		}
	}
	var failure error
	switch {
	case state == 4:
		failure = ErrMessageSelfVisible
	case state != 0:
		failure = fmt.Errorf("opendy: message refused (state %d)", state)
	case serverID == 0:
		failure = fmt.Errorf("%w: no server message id", ErrWriteUnconfirmed)
	}
	// A server message ID alone does not mean the other side got the message.
	if err := imReceiptError(check, imPathMessageSend, failure); err != nil {
		return 0, imSendError(err)
	}
	return serverID, nil
}

// imSendError marks an unreadable answer as one that does not tell whether the
// message was sent.
func imSendError(err error) error {
	if errors.Is(err, errIMUnreadable) {
		err = fmt.Errorf("%w: %w", ErrWriteUnconfirmed, err)
	}
	return fmt.Errorf("im send: %w", err)
}
