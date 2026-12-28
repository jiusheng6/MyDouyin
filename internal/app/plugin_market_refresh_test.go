package app

import (
	"errors"
	"strings"
	"testing"

	"douyin/internal/netproxy"
)

func TestFormatMarketRefreshError(t *testing.T) {
	proxyErr := &netproxy.MirrorError{
		Name: "plugins/index.json",
		Attempts: []netproxy.MirrorAttempt{
			{Mirror: "raw.githubusercontent.com", Err: errors.New(`Get "https://raw.githubusercontent.com/...": proxyconnect tcp: dial tcp: lookup phone: no such host`)},
		},
	}
	gotProxy := formatMarketRefreshError(proxyErr)
	if !strings.Contains(gotProxy, "代理连接失败") || !strings.Contains(gotProxy, "海外网络代理") {
		t.Fatalf("formatMarketRefreshError(proxy) = %q, want proxy guidance", gotProxy)
	}

	netErr := &netproxy.MirrorError{
		Name: "plugins/index.json",
		Attempts: []netproxy.MirrorAttempt{
			{Mirror: "wget.la", Err: errors.New("i/o timeout")},
		},
	}
	gotNet := formatMarketRefreshError(netErr)
	if !strings.Contains(gotNet, "刷新市场源失败") || !strings.Contains(gotNet, "网络超时") {
		t.Fatalf("formatMarketRefreshError(timeout) = %q, want timeout summary", gotNet)
	}
}
