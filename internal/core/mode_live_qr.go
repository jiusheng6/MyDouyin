package core

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"slices"
	"time"

	"douyin/internal/dy"
	"douyin/internal/live"
	"douyin/internal/live/douyu"
	"douyin/internal/live/huya"
	"douyin/internal/live/livehub"
)

// QRLogin is one of a mode's QR logins, for a mode with one per site: the client
// sends ID as the site of POST /auth/{mode}/qr/start.
type QRLogin struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

var qrLogins = map[Mode][]QRLogin{
	ModeLive: {
		{ID: string(live.PlatformHuya), Title: "虎牙扫码登录"},
		{ID: string(live.PlatformDouyu), Title: "斗鱼扫码登录"},
	},
}

// siteQRStarter is an optional adapter capability for a mode with QRLogins.
type siteQRStarter interface {
	QRStartSite(ctx context.Context, site string) (QRStart, error)
}

// liveQR is the 扫码登录 under way: huya's or douyu's.
type liveQR struct {
	id    string
	huya  *huya.QRLogin
	douyu *douyu.QRLogin
}

func (m *liveMode) QRStart(context.Context) (QRStart, error) {
	return QRStart{}, errBadRequest("请选择要登录的直播平台")
}

func (m *liveMode) QRStartSite(ctx context.Context, site string) (QRStart, error) {
	q := &liveQR{id: site + "-" + randHex(8)}
	st := QRStart{SessionID: q.id}
	switch live.Platform(site) {
	case live.PlatformHuya:
		q.huya = huya.NewQRLogin(m.huyaLoginBase)
		png, err := q.huya.Start(ctx)
		if err != nil {
			return QRStart{}, ErrUpstream(err)
		}
		st.QRURL = "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
		st.ExpiresInSec, st.Hint = 180, "打开虎牙直播 App 扫一扫"
	case live.PlatformDouyu:
		q.douyu = douyu.NewQRLogin(m.douyuLoginBase, nil)
		code, expires, err := q.douyu.Start(ctx)
		if err != nil {
			return QRStart{}, ErrUpstream(err)
		}
		st.QRURL, st.ExpiresInSec, st.Hint = code, expires, "打开斗鱼 App，在「我的」页面扫一扫"
	default:
		return QRStart{}, errBadRequest("这个直播平台不支持扫码登录：" + site)
	}
	st.PollIntervalSec = 2
	m.qrMu.Lock()
	m.qr = q
	m.qrMu.Unlock()
	return st, nil
}

func (m *liveMode) QRPoll(ctx context.Context, sessionID string) (QRPoll, error) {
	m.qrMu.Lock()
	q := m.qr
	m.qrMu.Unlock()
	expired := QRPoll{Status: QRExpired, Message: "二维码已过期，请刷新"}
	if q == nil || q.id != sessionID {
		return expired, nil
	}
	if q.huya != nil {
		stage, cookies, err := q.huya.Poll(ctx)
		switch {
		case errors.Is(err, huya.ErrQRExpired):
			return expired, nil
		case err != nil:
			return QRPoll{}, ErrUpstream(err)
		case stage == huya.QRConfirmed:
			return m.finishQR(q, live.PlatformHuya, cookies)
		case stage == huya.QRScanned:
			return QRPoll{Status: QRScanned, Message: "已扫码，请在手机上确认"}, nil
		}
		return QRPoll{Status: QRWaiting, Message: "等待扫码…"}, nil
	}
	state, cookies, _, err := q.douyu.Poll(ctx)
	switch {
	case err != nil:
		return QRPoll{}, ErrUpstream(err)
	case state == "expired":
		return expired, nil
	case state == "confirmed":
		return m.finishQR(q, live.PlatformDouyu, cookies)
	case state == "scanned":
		return QRPoll{Status: QRScanned, Message: "已扫码，请在手机上确认"}, nil
	}
	return QRPoll{Status: QRWaiting, Message: "等待扫码…"}, nil
}

// finishQR keeps the login the phone confirmed. It replaces the platform's saved
// one whole: cookies of the account before would mix two logins.
func (m *liveMode) finishQR(q *liveQR, p live.Platform, cookies []*http.Cookie) (QRPoll, error) {
	m.qrMu.Lock()
	if m.qr == q {
		m.qr = nil
	}
	m.qrMu.Unlock()
	domain := string(p) + ".com"
	list, _ := livehub.MergeDYCookies(nil, cookies, "."+domain, time.Now())
	i := slices.IndexFunc(webLogins[ModeLive], func(l WebLogin) bool { return l.Domains[0] == domain })
	if !slices.ContainsFunc(list, func(c dy.Cookie) bool { return slices.Contains(webLogins[ModeLive][i].SessionCookies, c.Name) }) {
		return QRPoll{Status: QRFailed, Message: livePlatformLabel(p) + "已确认扫码，但没有返回登录，请改用网页登录"}, nil
	}
	data, err := json.Marshal(list)
	if err != nil {
		return QRPoll{}, err
	}
	liveCookieFileMu.Lock()
	err = writeFileAtomic(filepath.Join(m.e.profileDir, string(p)+"-cookies.json"), data)
	liveCookieFileMu.Unlock()
	if err != nil {
		return QRPoll{}, err
	}
	return QRPoll{Status: QRConfirmed, Account: livePlatformLabel(p)}, nil
}
