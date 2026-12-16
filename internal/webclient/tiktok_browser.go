package webclient

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"

	"douyin/internal/tiktok"
)

type TikTokBrowserFunc func(context.Context, string, tiktok.VerifyRequest) (tiktok.VerifyView, error)

// Only an authenticated, same-origin HTTPS page may request a cropped
// challenge. The gateway authenticates the owner independently on each POST.
func (s *sessions) tiktokVerification(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	fail := func(status int, code, msg string) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": msg}})
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		fail(405, "method", "只支持 POST 请求")
		return
	}
	origins, sites := r.Header.Values("Origin"), r.Header.Values("Sec-Fetch-Site")
	proto := r.Header.Values("X-Forwarded-Proto")
	cookie, err := r.Cookie(cookieName)
	if s.password == "" || err != nil || cookie.Value == "" ||
		(r.TLS == nil && (len(proto) != 1 || proto[0] != "https")) ||
		len(origins) != 1 || !strings.EqualFold(origins[0], "https://"+r.Host) ||
		len(sites) > 1 || (len(sites) == 1 && sites[0] != "same-origin") {
		fail(403, "forbidden", "请在已登录的本站 HTTPS 页面操作")
		return
	}
	if s.tiktokBrowser == nil {
		fail(503, "unavailable", tiktok.ErrVerificationUnavailable.Error())
		return
	}
	ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if len(r.Header.Values("Content-Type")) != 1 || ct != "application/json" || r.Header.Get("Content-Encoding") != "" || r.URL.RawQuery != "" {
		fail(415, "unsupported", "只支持 JSON 请求")
		return
	}
	const maxBody = 8192
	if r.ContentLength > maxBody {
		fail(413, "size", "请求过大")
		return
	}
	var input tiktok.VerifyRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	dec.DisallowUnknownFields()
	if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF || !input.Valid() {
		fail(400, "invalid", tiktok.ErrVerificationInput.Error())
		return
	}
	owner := s.digest("tiktok-browser", cookie.Value)
	result, err := s.tiktokBrowser(r.Context(), owner, input)
	switch {
	case err == nil:
		_ = json.NewEncoder(w).Encode(result)
	case errors.Is(err, tiktok.ErrNeedLogin):
		fail(401, "need_login", "请先在客户端授权当前 TikTok 账号")
	case errors.Is(err, tiktok.ErrVerificationBusy):
		fail(409, "tiktok_verifying", tiktok.ErrVerificationBusy.Error())
	case errors.Is(err, tiktok.ErrVerificationExpired):
		fail(410, "expired", tiktok.ErrVerificationExpired.Error())
	case errors.Is(err, tiktok.ErrVerificationInput):
		fail(409, "stale_frame", tiktok.ErrVerificationInput.Error())
	case errors.Is(err, tiktok.ErrVerificationVideo):
		fail(409, "stale_video", tiktok.ErrVerificationVideo.Error())
	case errors.Is(err, tiktok.ErrCookieStore):
		fail(503, "storage", "无法保存 TikTok 网页状态，请检查数据卷和密钥")
	default:
		fail(503, "unavailable", "暂时无法打开 TikTok 官方验证区域，请重新打开或稍后重试")
	}
}
