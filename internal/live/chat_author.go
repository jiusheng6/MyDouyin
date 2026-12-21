package live

import (
	"net/url"
	"strings"
	"unicode"
)

// ChatAuthor holds optional decorations carried by the chat protocol. Never
// query a profile per message or infer a viewer's photo from their nickname.
type ChatAuthor struct {
	Avatar string      `json:"avatar,omitempty"`
	Badges []ChatBadge `json:"badges,omitempty"`
}

type ChatBadge struct {
	Kind  uint64 `json:"kind,omitempty"`
	Label string `json:"label,omitempty"`
	Icon  string `json:"icon,omitempty"`
}

var chatImageDomains = map[Platform][]string{
	PlatformDouyin:    {"douyinpic.com", "douyincdn.com", "byteimg.com", "douyinstatic.com", "douyin.com", "douyinliving.com"},
	PlatformBili:      {"hdslb.com", "bilibili.com", "biliimg.com"},
	PlatformHuya:      {"huya.com", "msstatic.com", "huyaimg.com"},
	PlatformDouyu:     {"douyu.com", "douyucdn.cn", "douyutv.com"},
	PlatformPandaLive: {"pandalive.co.kr"},
	PlatformYouTube:   {"ytimg.com", "ggpht.com", "googleusercontent.com", "youtube.com"},
	PlatformTwitch:    {"jtvnw.net", "twitchcdn.net"},
}

// ChatImageURL limits untrusted chat image references (including relayed
// messages) to a platform CDN. Older feeds still send http or // URLs.
func ChatImageURL(platform Platform, raw string) string {
	if raw == "" || len(raw) > 4096 {
		return ""
	}
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "//") {
		raw = "https:" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.Port() != "" || u.Host == "" {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	for _, root := range chatImageDomains[platform] {
		if host == root || strings.HasSuffix(host, "."+root) {
			u.Scheme = "https"
			return u.String()
		}
	}
	return ""
}

func NewChatAuthor(platform Platform, avatar string, badges ...ChatBadge) *ChatAuthor {
	a := ChatAuthor{Avatar: ChatImageURL(platform, avatar)}
	for _, b := range badges {
		b.Icon = ChatImageURL(platform, b.Icon)
		b.Label = strings.TrimSpace(b.Label)
		if len(b.Label) > 256 || strings.IndexFunc(b.Label, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) }) >= 0 {
			b.Label = ""
		}
		if r := []rune(b.Label); len(r) > 16 {
			b.Label = string(r[:15]) + "…"
		}
		if b.Label != "" || b.Icon != "" {
			a.Badges = append(a.Badges, b)
		}
		if len(a.Badges) == 4 {
			break
		}
	}
	if a.Avatar == "" && len(a.Badges) == 0 {
		return nil
	}
	return &a
}
