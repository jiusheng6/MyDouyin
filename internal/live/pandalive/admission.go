package pandalive

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"douyin/internal/live"
)

// Admission is a read-only price notice. A token is issued only to an
// interactive player for a specific account, session, room and broadcast.
type Admission struct {
	Room       string             `json:"room"`
	Account    string             `json:"account"`
	Kind       live.PandaRoomType `json:"kind"`
	Hearts     int64              `json:"hearts"`
	Balance    *int64             `json:"balance,omitempty"`
	Token      string             `json:"token,omitempty"`
	Updated    bool               `json:"updated,omitempty"`
	ReplayHint string             `json:"replayHint,omitempty"`
	FanRule    *FanRule           `json:"fanRule,omitempty"`
}

// The room can be broadcasting a recording even when isLive is true.
// Match only explicit title markers, not words such as 녹음 or 재방문.
var replayMarker = regexp.MustCompile(`(?i)[\[【(（〈<［]\s*(녹|녹방|녹화|녹화방송|재방|재방송|录播|回放|replay)\s*[\]】)）〉>］]|(?:^|[^\p{L}\p{N}])(녹방|녹화\s*방송|재방송|录播|回放|replay)(?:$|[^\p{L}\p{N}])`)

func ReplayHint(title string) string {
	if match := replayMarker.FindStringSubmatch(title); match != nil {
		return strings.Join(strings.Fields(match[1]+match[2]), " ")
	}
	return ""
}

func (*Admission) Error() string { return "PandaLive 需要确认入场条件" }

func (a *Admission) ValidFor(room string) bool {
	return a != nil && strings.EqualFold(a.Room, room) && a.Account != "" && len(a.Account) <= 256 &&
		(a.Kind == live.PandaFan || a.Kind == live.PandaCharge) &&
		a.Hearts > 0 && a.Hearts <= 1<<53-1 && (a.Balance == nil || *a.Balance >= 0) &&
		(a.Token == "" || (len(a.Token) <= 96 && a.Balance != nil && *a.Balance >= a.Hearts))
}

var (
	ErrAdmissionChanged = errors.New("入场确认已失效，请重新检查房间和余额")
	ErrAdmissionPending = errors.New("已提交赞助，请先核对余额。重新检查只会查询观看权限，不会重复扣费")
	ErrAdmissionDenied  = errors.New("PandaLive 暂未提供可确认的入场价格，请稍后重新检查")
)

type admissionKey struct{}
type admissionRequest struct{ owner, token string }

// WithAdmission enables price prompts. Only the explicit confirm action
// supplies a token. Do not propagate this context to chat or retries.
func WithAdmission(ctx context.Context, owner, token string) context.Context {
	return context.WithValue(ctx, admissionKey{}, admissionRequest{owner, token})
}

func admissionFrom(ctx context.Context) admissionRequest {
	a, _ := ctx.Value(admissionKey{}).(admissionRequest)
	return a
}

type admissionTarget struct {
	room, channel, cast string
	kind                live.PandaRoomType
	password, adult     bool
	replayHint          string
}

type admissionTicket struct {
	target  admissionTarget
	rule    FanRule
	owner   string
	price   int64
	balance int64
	expires time.Time
}

func targetFor(st live.RoomStatus) admissionTarget {
	hint := ReplayHint(st.Title)
	if st.PandaReplay {
		hint = "rec"
	}
	return admissionTarget{strings.ToLower(st.RoomID), st.RealRoomID, st.PandaCast, st.PandaRoomType, st.PasswordRequired, st.IsAdult, hint}
}

// All ticket and pending state is protected by p.mu and cleared on login changes.
func (p *Provider) claimAdmission(s *session, req admissionRequest, target admissionTarget) (admissionTicket, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	ticket, ok := p.tickets[req.token]
	if !ok || req.owner == "" || ticket.owner != req.owner || p.current != s {
		return admissionTicket{}, ErrAdmissionChanged
	}
	delete(p.tickets, req.token)
	if target != ticket.target || !time.Now().Before(ticket.expires) {
		return admissionTicket{}, ErrAdmissionChanged
	}
	return ticket, nil
}

func (p *Provider) admit(ctx context.Context, s *session, st live.RoomStatus, referer string, form url.Values, result *response) error {
	req := admissionFrom(ctx)
	target := targetFor(st)
	var ticket admissionTicket
	if req.token != "" {
		var err error
		ticket, err = p.claimAdmission(s, req, target)
		if err != nil {
			return err
		}
	}
	// Even a confirmed request must ask for watch first. A successful
	// watch means existing access and must never be followed by sponsorship.
	err := p.postCurrent(ctx, s, "live/play", referer, form, result)
	if err == nil || !errors.Is(err, errNeedsAdmission) {
		return err
	}
	if target.kind == "" || s.name == "" || req.owner == "" {
		return ErrAdmissionDenied
	}
	var info struct{ NeedCoin json.RawMessage }
	if json.Unmarshal(result.ErrorData.Info, &info) != nil {
		return ErrAdmissionDenied
	}
	price, e := strconv.ParseInt(chatScalar(info.NeedCoin), 10, 64)
	if e != nil || price <= 0 || price > 1<<53-1 {
		return ErrAdmissionDenied
	}
	a := &Admission{Room: st.RoomID, Account: s.name, Kind: target.kind, Hearts: price, ReplayHint: target.replayHint}
	// Only a missing entitlement needs the channel's grade terms. Never
	// substitute the grade threshold for the actual watch quote.
	var rule FanRule
	if target.kind == live.PandaFan {
		if r, e := p.readCreator(ctx, s, st.RoomID); e == nil && r.Media != nil &&
			chatScalar(r.BJInfo.Idx) == target.channel && chatScalar(r.Media.Code) == target.cast {
			a.FanRule = r.fanRule()
			if a.FanRule != nil {
				rule = *a.FanRule
			}
		}
		if req.token != "" && ticket.rule != rule {
			return ErrAdmissionChanged
		}
	}
	balance, e := p.balance(ctx, s)
	if e != nil {
		if IsLoginExpired(e) || ctx.Err() != nil || p.session() != s {
			return e
		}
		return a
	}
	a.Balance = &balance
	a.Updated = req.token != "" && (price != ticket.price || balance != ticket.balance)
	if balance < price || result.ErrorData.Code == "needCoinPurchase" || target.cast == "" || s.id == "" && s.idx <= 0 {
		return a
	}
	if req.token != "" {
		// The website's sponsorship request only takes the channel ID.
		// Check the broadcast again after fetching the balance.
		fresh, err := p.status(ctx, s, st.RoomID)
		if err != nil || targetFor(fresh) != target || fresh.State != live.StateLive {
			return ErrAdmissionChanged
		}
	}
	now := time.Now()
	p.mu.Lock()
	if p.current != s || ctx.Err() != nil {
		p.mu.Unlock()
		return context.Canceled
	}
	if now.Before(p.pending[target.channel]) {
		p.mu.Unlock()
		return ErrAdmissionPending
	}
	if req.token == "" || a.Updated || !now.Before(ticket.expires) {
		if p.tickets == nil {
			p.tickets = make(map[string]admissionTicket)
		}
		for k, q := range p.tickets {
			if !now.Before(q.expires) {
				delete(p.tickets, k)
			}
		}
		if len(p.tickets) < 64 {
			a.Token = rand.Text()
			p.tickets[a.Token] = admissionTicket{target: target, rule: rule, owner: req.owner, price: price, balance: balance, expires: now.Add(90 * time.Second)}
		}
		p.mu.Unlock()
		return a
	}
	// Reserve before network I/O. Invalidate outstanding confirmations for
	// this channel across all windows, even if the upstream reply is lost.
	if p.pending == nil {
		p.pending = make(map[string]time.Time)
	}
	for k, until := range p.pending {
		if !now.Before(until) {
			delete(p.pending, k)
		}
	}
	p.pending[target.channel] = now.Add(90 * time.Second)
	for k, q := range p.tickets {
		if q.target.channel == target.channel {
			delete(p.tickets, k)
		}
	}
	p.mu.Unlock()

	// Only the freshly verified server price is sent. The client cannot
	// choose an arbitrary amount or recipient. No retries of this POST.
	pay := url.Values{"action": {"spon"}, "userId": {target.channel}, "heart": {strconv.FormatInt(price, 10)}}
	if form.Has("password") {
		pay.Set("password", form.Get("password"))
	}
	var receipt response
	if err := p.postCurrent(ctx, s, "live/play", referer, pay, &receipt); err != nil {
		return ErrAdmissionPending
	}
	if receipt.Media != nil && receipt.PlayMode == "play" && len(receipt.PlayList.HLS)+len(receipt.PlayList.HLS2)+len(receipt.PlayList.HLS3) > 0 {
		*result = receipt
		return nil
	}
	*result = response{}
	if err := p.postCurrent(ctx, s, "live/play", referer, form, result); err != nil {
		return ErrAdmissionPending
	}
	return nil
}

var errNeedsAdmission = errors.New("PandaLive 需要入场授权")
