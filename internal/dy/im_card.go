package dy

import (
	"cmp"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
)

// Different Douyin clients wrap the work in different card envelopes.
// Read only known containers. Never treat a sender, conversation or generic
// card ID as a work, or navigate to the supplied URL.
type imCardFields map[string]json.RawMessage

// Use only an explicit extension in the member's conversation settings.
// A group-wide posting ban is unrelated to the user's notification choice.
func imExplicitMute(raw []byte) bool {
	settings, _ := fields(raw)
	for _, x := range settings {
		if len(x.raw) == 0 {
			continue
		}
		pair, err := fields(x.raw)
		if err != nil || len(pair) != 2 || pair[0].n != 1 || pair[1].n != 2 {
			continue
		}
		switch string(pair[0].raw) {
		case "mute", "is_mute", "s:mute", "a:is_mute":
			return string(pair[1].raw) == "1" || string(pair[1].raw) == "true"
		}
	}
	return false
}

// Group service messages may carry the human-readable description on
// the action or in a nested template instead of the top-level tips.
func imNotice(raw []byte) string {
	if len(raw) > 128<<10 {
		return ""
	}
	var o imCardFields
	if json.Unmarshal(raw, &o) != nil {
		return ""
	}
	if text := o.text("notice", "system_message", "system_tips", "tips_text", "notice_text", "tips_content"); text != "" {
		return text
	}
	for _, key := range []string{"tips", "notice", "system_message", "action", "actions", "content", "data", "message"} {
		b := o[key]
		if len(b) == 0 {
			continue
		}
		var tip imTip
		if json.Unmarshal(b, &tip) == nil && tip.Tips != "" {
			return tip.text()
		}
		var inner imCardFields
		if json.Unmarshal(b, &inner) == nil {
			if text := inner.text("notice", "tips_text", "notice_text", "system_tips"); text != "" {
				return text
			}
			if key == "notice" || key == "tips" || key == "system_message" {
				if text := inner.text("text", "content", "title"); text != "" {
					return text
				}
			}
		}
	}
	return ""
}

func (o imCardFields) text(keys ...string) string {
	for _, k := range keys {
		var v string
		if b := o[k]; len(b) > 0 && b[0] == '"' && json.Unmarshal(b, &v) == nil && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func imWorkID(id string) string {
	if len(id) == 0 || len(id) > 20 || id[0] == '0' {
		return ""
	}
	if _, err := strconv.ParseUint(id, 10, 64); err != nil {
		return ""
	}
	return id
}

func imWorkLink(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Port() != "" {
		return "", false
	}
	switch u.Scheme {
	case "https":
		switch strings.ToLower(u.Hostname()) {
		case "www.douyin.com", "douyin.com", "www.iesdouyin.com", "m.douyin.com":
		default:
			return "", false
		}
		path := strings.TrimPrefix(strings.Trim(u.Path, "/"), "share/")
		kind, id, ok := strings.Cut(path, "/")
		if ok && (kind == "video" || kind == "note") {
			return imWorkID(id), kind == "note"
		}
		return imWorkID(u.Query().Get("modal_id")), false
	case "snssdk1128", "aweme":
		switch u.Host {
		case "aweme", "detail", "video", "note":
			return imWorkID(cmp.Or(strings.Trim(u.Path, "/"), u.Query().Get("aweme_id"), u.Query().Get("item_id"))), u.Host == "note"
		}
	}
	return "", false
}

func (o imCardFields) cover() string {
	for _, key := range []string{"cover_url", "cover", "coverUrl", "thumb_url", "image_url", "origin_cover", "dynamic_cover"} {
		raw := o.text(key)
		if raw == "" && len(o[key]) > 0 {
			var a addr
			if json.Unmarshal(o[key], &a) == nil {
				raw = a.first()
			}
		}
		if raw == "" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
			continue
		}
		host := strings.ToLower(u.Hostname())
		for _, suffix := range []string{".douyinpic.com", ".douyincdn.com", ".douyin.com", ".byteimg.com", ".pstatp.com", ".toutiaoimg.com", ".amemv.com"} {
			if strings.HasSuffix(host, suffix) {
				return raw
			}
		}
	}
	return ""
}

const unknownIMCard = "[分享或卡片，请在抖音里查看]"

func imCard(kind uint64, content []byte, text string) (Share, string) {
	if len(content) > 512<<10 {
		return Share{}, cmp.Or(text, unknownIMCard)
	}
	var s Share
	var summary string
	remaining := 16
	var read func(json.RawMessage, int)
	read = func(raw json.RawMessage, depth int) {
		if len(raw) == 0 || depth > 3 || remaining == 0 {
			return
		}
		remaining--
		if raw[0] == '"' {
			var nested string
			if json.Unmarshal(raw, &nested) != nil {
				return
			}
			raw = []byte(nested)
		}
		var o imCardFields
		if json.Unmarshal(raw, &o) != nil {
			return
		}
		title := o.text("content_title", "title", "aweme_title", "desc", "item_title")
		if kind == 26 && depth == 0 { // The link title is not the shared video's title.
			title = o.text("content_title", "aweme_title", "item_title")
		}
		s.Title = cmp.Or(s.Title, title)
		summary = cmp.Or(summary, o.text("description", "sub_title", "subtitle", "push_detail", "hint", "text", "display_name"))
		s.Comment = cmp.Or(s.Comment, o.text("comment", "comment_text"))
		s.Commenter = cmp.Or(s.Commenter, o.text("comment_user_name", "commentUserName"))
		s.Cover = cmp.Or(s.Cover, o.cover())
		if s.ID == "" {
			for _, key := range []string{"itemId", "item_id", "aweme_id", "awemeId", "item_id_str", "aweme_id_str", "itemID", "awemeID"} {
				var id flexID
				if v := o[key]; len(v) != 0 && json.Unmarshal(v, &id) == nil {
					if s.ID = imWorkID(string(id)); s.ID != "" {
						break
					}
				}
			}
			if s.ID == "" {
				for _, key := range []string{"share_url", "jump_url", "web_url", "schema", "schema_url", "open_url", "url", "link"} {
					if link := o.text(key); link != "" {
						if s.ID, s.Album = imWorkLink(link); s.ID != "" {
							break
						}
					}
				}
			}
		}
		if string(o["aweme_type"]) == "68" || string(o["aweType"]) == "7700" {
			s.Album = true
		}
		for _, key := range []string{"aweme_info", "awemeInfo", "aweme", "item_info", "itemInfo", "item", "card_info", "card", "share_info", "content", "data", "extra", "video", "action", "actions", "message", "card_data", "aweme_detail"} {
			if len(o[key]) != 0 {
				read(o[key], depth+1)
			}
		}
	}
	read(content, 0)
	if s.ID == "" {
		if text != "" {
			return Share{}, text
		}
		if label := cmp.Or(s.Title, summary, s.Comment); label != "" {
			return Share{}, "[分享] " + label
		}
		return Share{}, unknownIMCard
	}
	s.Album = s.Album || kind == 77
	s.Title = cmp.Or(s.Title, summary)
	switch {
	case s.Comment != "":
		return s, "[评论] " + s.Comment
	case s.Album:
		return s, strings.TrimSpace("[图文] " + s.Title)
	default:
		return s, strings.TrimSpace("[视频] " + s.Title)
	}
}
