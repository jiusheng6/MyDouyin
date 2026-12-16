package dy

import (
	"net/url"
	"strings"
)

// Restrict both the gift picker and incoming gift images to Douyin's CDNs.
func liveGiftIconURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" ||
		!(strings.HasSuffix(u.Host, ".douyinpic.com") || strings.HasSuffix(u.Host, ".douyincdn.com") ||
			strings.HasSuffix(u.Host, ".byteimg.com") || strings.HasSuffix(u.Host, ".douyinstatic.com")) {
		return ""
	}
	return raw
}
