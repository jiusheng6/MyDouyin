package douyu

import (
	"cmp"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"douyin/internal/live"
)

const (
	qrLoginReferer = "https://passport.douyu.com/index/login?client_id=1"
	qrLoginUA      = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/136.0.0.0 Safari/537.36"
)

// QRLogin is one 扫码登录 against 斗鱼 Passport: /scan/generateCode gives the code,
// /japi/scan/auth is asked until the phone confirms, and the callback it then
// names sets the login's cookies.
type QRLogin struct {
	base   string
	client *http.Client
	code   string

	mu      sync.Mutex
	cookies map[string]*http.Cookie
}

// NewQRLogin starts a 扫码登录 against base, passport.douyu.com when "", over
// baseTransport, the default one when nil.
func NewQRLogin(base string, baseTransport http.RoundTripper) *QRLogin {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		base = defaultPassportBaseURL
	}
	jar, _ := cookiejar.New(nil)
	var rt http.RoundTripper
	if baseTransport != nil {
		if tr, ok := baseTransport.(*http.Transport); ok {
			cloned := tr.Clone()
			if cloned.TLSClientConfig == nil {
				cloned.TLSClientConfig = &tls.Config{}
			} else {
				cloned.TLSClientConfig = cloned.TLSClientConfig.Clone()
			}
			if len(cloned.TLSClientConfig.CipherSuites) == 0 {
				cloned.TLSClientConfig.CipherSuites = live.LegacyCipherSuites()
			}
			rt = cloned
		} else {
			rt = baseTransport
		}
	} else {
		cloned := http.DefaultTransport.(*http.Transport).Clone()
		cloned.TLSClientConfig = &tls.Config{CipherSuites: live.LegacyCipherSuites()}
		rt = cloned
	}
	return &QRLogin{
		base:    base,
		client:  &http.Client{Transport: rt, Jar: jar, Timeout: 15 * time.Second},
		cookies: map[string]*http.Cookie{},
	}
}

func (d *QRLogin) keep(cs []*http.Cookie) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, ck := range cs {
		if ck.MaxAge < 0 || strings.TrimSpace(ck.Value) == "" {
			delete(d.cookies, ck.Name)
			continue
		}
		d.cookies[ck.Name] = ck
	}
}

func (d *QRLogin) do(req *http.Request) ([]byte, error) {
	req.Header.Set("User-Agent", qrLoginUA)
	req.Header.Set("Referer", qrLoginReferer)
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	resp, err := d.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	d.keep(resp.Cookies())
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("斗鱼登录接口 HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 2<<20))
}

// Start gets a code: the URL to show as a QR code, and the seconds it lasts.
func (d *QRLogin) Start(ctx context.Context) (qrURL string, expiresIn int, err error) {
	form := url.Values{"client_id": {"1"}, "isMultiAccount": {"0"}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.base+"/scan/generateCode", strings.NewReader(form))
	if err != nil {
		return "", 0, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	raw, err := d.do(req)
	if err != nil {
		return "", 0, err
	}
	var env struct {
		Error int    `json:"error"`
		Msg   string `json:"msg"`
		Data  struct {
			Code   string `json:"code"`
			URL    string `json:"url"`
			Expire int    `json:"expire"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return "", 0, fmt.Errorf("解析斗鱼二维码响应失败：%w", err)
	}
	if env.Error != 0 || strings.TrimSpace(env.Data.Code) == "" || strings.TrimSpace(env.Data.URL) == "" {
		return "", 0, fmt.Errorf("获取斗鱼二维码失败（%d）：%s", env.Error, env.Msg)
	}
	d.code = strings.TrimSpace(env.Data.Code)
	exp := env.Data.Expire
	if exp <= 0 {
		exp = 300
	}
	return strings.TrimSpace(env.Data.URL), exp, nil
}

// Poll asks once where the code is: waiting, scanned, expired, or confirmed with
// the login's cookies.
func (d *QRLogin) Poll(ctx context.Context) (state string, cookies []*http.Cookie, msg string, err error) {
	if d.code == "" {
		return "expired", nil, "斗鱼二维码未初始化", nil
	}
	q := url.Values{
		"time": {strconv.FormatInt(time.Now().UnixMilli(), 10)},
		"code": {d.code},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, d.base+"/japi/scan/auth?"+q.Encode(), nil)
	if err != nil {
		return "", nil, "", err
	}
	raw, err := d.do(req)
	if err != nil {
		return "", nil, "", err
	}
	var env struct {
		Error int    `json:"error"`
		Msg   string `json:"msg"`
		Data  struct {
			URL string `json:"url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return "", nil, "", fmt.Errorf("解析斗鱼扫码状态失败：%w", err)
	}
	switch env.Error {
	case -2:
		return "waiting", nil, cmp.Or(env.Msg, "请打开斗鱼 App 扫码"), nil
	case 1:
		return "scanned", nil, cmp.Or(env.Msg, "已扫码，请在手机确认登录"), nil
	case -1:
		return "expired", nil, cmp.Or(env.Msg, "二维码已过期"), nil
	case 0:
		cbURL := strings.TrimSpace(env.Data.URL)
		if strings.HasPrefix(cbURL, "//") {
			cbURL = "https:" + cbURL
		} else if strings.HasPrefix(cbURL, "/") {
			cbURL = d.base + cbURL
		}
		if cbURL != "" {
			sep := "?"
			if strings.Contains(cbURL, "?") {
				sep = "&"
			}
			cbReq, rerr := http.NewRequestWithContext(ctx, http.MethodGet, cbURL+sep+"callback=appClient_json_callback", nil)
			if rerr == nil {
				_, _ = d.do(cbReq)
			}
		}
		d.mu.Lock()
		out := make([]*http.Cookie, 0, len(d.cookies))
		for _, ck := range d.cookies {
			out = append(out, ck)
		}
		d.mu.Unlock()
		return "confirmed", out, "登录成功", nil
	default:
		return "waiting", nil, env.Msg, nil
	}
}
