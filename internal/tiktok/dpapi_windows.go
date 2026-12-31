//go:build windows

package tiktok

import "douyin/internal/securestore"

func defaultCookieProtector() CookieProtector {
	return securestore.DPAPI("MyDouyin.TikTok.Cookies.v1")
}
