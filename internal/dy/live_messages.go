package dy

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"douyin/internal/live"
)

// LiveMessage is a comment, a gift combo, or a change to the room's 福袋.
type LiveMessage struct {
	ID        uint64
	User      string
	Avatar    string
	Text      string
	GiftCount uint64
	GiftIcon  string
	Badges    []LiveBadge
	Lottery   LiveLottery
}

type LiveBadge = live.ChatBadge

// LiveMessages decodes a binary push from the live page's WebSocket.
func LiveMessages(frame []byte) ([]LiveMessage, error) {
	push, err := fields(frame)
	if err != nil {
		return nil, err
	}
	data := protoField(push, 8).raw
	if len(data) == 0 {
		return nil, nil // heartbeat or acknowledgement
	}
	if bytes.HasPrefix(data, []byte{0x1f, 0x8b}) {
		r, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		defer r.Close()
		const limit = 4 << 20
		data, err = io.ReadAll(io.LimitReader(r, limit+1))
		if err != nil {
			return nil, err
		}
		if len(data) > limit {
			return nil, errors.New("dy: live push exceeds decode limit")
		}
	}
	batch, err := fields(data)
	if err != nil {
		return nil, err
	}
	return liveMessages(batch), nil
}

func liveMessages(batch []field) []LiveMessage {
	var out []LiveMessage
	for _, entry := range batch {
		if entry.n != 1 {
			continue
		}
		msg, err := fields(entry.raw)
		if err != nil {
			continue
		}
		kind := string(protoField(msg, 1).raw)
		switch kind {
		case "WebcastChatMessage", "WebcastGiftMessage", "WebcastLotteryEventMessage", "WebcastLotteryEventNewMessage", "WebcastLotteryDrawResultEventMessage":
		default:
			continue
		}
		payload, err := fields(protoField(msg, 2).raw)
		if err != nil {
			continue
		}
		// The message's own ID, which the send receipt's msg_id_str names too,
		// is its Common's; the envelope's (field 3) is the push's alone (#17).
		common, _ := fields(protoField(payload, 1).raw)
		m := LiveMessage{ID: cmp.Or(protoField(common, 2).v, protoField(msg, 3).v)}
		switch kind {
		case "WebcastChatMessage":
			m.User, m.Avatar, m.Badges = liveUser(protoField(payload, 2).raw)
			m.Text = string(protoField(payload, 3).raw)
		case "WebcastGiftMessage":
			m.User, m.Avatar, m.Badges = liveUser(protoField(payload, 7).raw)
			gift, _ := fields(protoField(payload, 15).raw)
			m.Text = string(protoField(gift, 16).raw)
			m.GiftCount = max(uint64(1), protoField(payload, 6).v)
			image, _ := fields(protoField(gift, 1).raw)
			for _, f := range image {
				if f.n == 1 {
					if m.GiftIcon = liveGiftIconURL(string(f.raw)); m.GiftIcon != "" {
						break
					}
				}
			}
		case "WebcastLotteryEventMessage", "WebcastLotteryEventNewMessage", "WebcastLotteryDrawResultEventMessage":
			m.Lottery.ID = protoField(payload, 2).v
			draw := protoField(payload, 5).v
			if kind != "WebcastLotteryDrawResultEventMessage" && protoField(payload, 3).v == lotteryInProgress && draw > 0 {
				m.Lottery.DrawAt = time.Unix(int64(draw), 0)
				m.Lottery.Prize = strings.ToValidUTF8(string(protoField(payload, 18).raw), "")
			}
		}
		if m.Lottery.ID != 0 || m.Text != "" && utf8.ValidString(m.Text) {
			out = append(out, m)
		}
	}
	return out
}

// Image.url_list is repeated field 1. Skip a bad first CDN candidate.
func liveImageURL(fs []field) string {
	for _, f := range fs {
		if f.n == 1 {
			if u := live.ChatImageURL(live.PlatformDouyin, string(f.raw)); u != "" {
				return u
			}
		}
	}
	return ""
}

func liveUser(data []byte) (string, string, []LiveBadge) {
	user, _ := fields(data)
	name := string(protoField(user, 3).raw)
	var avatar string
	for _, n := range []int{9, 10, 11} {
		img, _ := fields(protoField(user, n).raw)
		if avatar = liveImageURL(img); avatar != "" {
			break
		}
	}
	var badges []LiveBadge
	add := func(badge LiveBadge) {
		if (badge.Label != "" || badge.Icon != "") && len(badges) < 4 && !slices.Contains(badges, badge) {
			badges = append(badges, badge)
		}
	}
	if public := protoField(user, 78); public.n != 0 {
		// The public comment area sends a map and a separate, packed display order.
		fs, err := fields(public.raw)
		if err != nil {
			return name, avatar, nil
		}
		byID := make(map[uint64]LiveBadge)
		var order []uint64
		for _, f := range fs {
			switch f.n {
			case 1:
				entry, err := fields(f.raw)
				if err == nil {
					byID[protoField(entry, 1).v] = decodeLiveBadge(protoField(entry, 2).raw)
				}
			case 2:
				if f.raw == nil {
					order = append(order, f.v)
					continue
				}
				for data := f.raw; len(data) > 0; {
					id, n := binary.Uvarint(data)
					if n <= 0 {
						break
					}
					order = append(order, id)
					data = data[n:]
				}
			}
		}
		for _, id := range order {
			add(byID[id])
		}
		return name, avatar, badges
	}
	for _, f := range user {
		if f.n == 21 {
			add(decodeLiveBadge(f.raw))
		}
	}
	return name, avatar, badges
}

func decodeLiveBadge(data []byte) LiveBadge {
	fs, err := fields(data)
	if err != nil {
		return LiveBadge{}
	}
	icon := liveImageURL(fs)
	kind := protoField(fs, 6).v
	content, _ := fields(protoField(fs, 8).raw)
	level := protoField(content, 3).v
	if level > 999 {
		level = 0
	}
	label := badgeCaption(protoField(content, 4).raw)
	name := badgeCaption(protoField(content, 1).raw)
	switch kind {
	case 1:
		if level > 0 {
			label = fmt.Sprintf("荣誉 %d", level)
		}
	case 7, 51:
		kind = 7
		// ImageContent's accessibility text isn't a club name.
		for _, v := range []*string{&name, &label} {
			if strings.HasPrefix(*v, "粉丝团等级") && strings.HasSuffix(*v, "级勋章") {
				if level == 0 {
					if n, err := strconv.ParseUint(strings.TrimSuffix(strings.TrimPrefix(*v, "粉丝团等级"), "级勋章"), 10, 16); err == nil && n <= 999 {
						level = n
					}
				}
				*v = "粉丝团"
			}
		}
		if level > 0 {
			// Compact medals may only carry alternative text. Retain a
			// supplied club name but do not repeat a level in that text.
			number := strconv.FormatUint(level, 10)
			if name == "" || name == "粉丝团" || name == number {
				name = label
			}
			for _, suffix := range []string{" Lv." + number, " " + number, number + "级"} {
				if strings.HasSuffix(name, suffix) {
					name = strings.TrimSpace(strings.TrimSuffix(name, suffix))
					break
				}
			}
			if name == "" || name == number || name == "Lv."+number {
				name = "粉丝团"
			}
			// Truncate the name alone, so a long club name cannot hide its level.
			name = compactBadgeCaption(name, 15-len(number))
			label = name + " " + number
		} else if label == "" {
			label = name
		}
	case 27:
		if label == "" && (name == "房管" || name == "管理员" || name == "主播") {
			label = name
		}
	}
	if label == "" && icon == "" {
		return LiveBadge{}
	}
	return LiveBadge{Kind: kind, Icon: icon, Label: compactBadgeCaption(label, 16)}
}

func badgeCaption(raw []byte) string {
	if len(raw) > 256 || !utf8.Valid(raw) {
		return ""
	}
	s := strings.TrimSpace(string(raw))
	if strings.IndexFunc(s, unicode.IsControl) >= 0 || strings.ContainsAny(s, "\u2028\u2029\u202a\u202b\u202c\u202d\u202e\u2066\u2067\u2068\u2069") {
		return ""
	}
	return s
}

func compactBadgeCaption(s string, limit int) string {
	if utf8.RuneCountInString(s) > limit {
		return string([]rune(s)[:limit-1]) + "…"
	}
	return s
}

func protoField(fs []field, number int) field {
	for _, f := range fs {
		if f.n == number {
			return f
		}
	}
	return field{}
}
