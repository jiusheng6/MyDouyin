package tiktok

import (
	"net/http"
	"net/url"

	"douyin/internal/netproxy"
)

// ParseProxy validates an optional proxy URL for overseas requests.
func ParseProxy(raw string) (*url.URL, error) {
	return netproxy.Parse(raw)
}

// SetProxy sets the proxy TikTok's requests go through; "" reverts to auto-detection.
func (c *Client) SetProxy(raw string) error {
	if err := c.proxy.Set(raw); err != nil {
		return err
	}
	if tr, ok := c.http.Transport.(*http.Transport); ok {
		tr.CloseIdleConnections()
	}
	return nil
}

func (c *Client) proxyFor(r *http.Request) (*url.URL, error) {
	return c.proxy.Proxy(r)
}

func newTransport(proxy func(*http.Request) (*url.URL, error)) *http.Transport {
	return netproxy.NewTransport(proxy)
}
