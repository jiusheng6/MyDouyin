package app

import (
	"fmt"
	"hash/crc32"
	"math"
	"slices"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"

	livepkg "douyin/internal/live"
)

type liveChatKind uint8

const (
	liveChatMessage liveChatKind = iota
	liveChatGift
	liveChatSuperChat
	liveChatNotice
)

// liveChatItem is one platform-agnostic entry in a live room's interaction drawer.
type liveChatItem struct {
	Author     *livepkg.ChatAuthor
	Key        any
	Kind       liveChatKind
	User       string
	UserColor  uint32 // optional 0xRRGGBB accent for User
	Badge      string // optional short pill before User (fan medal or role)
	BadgeColor uint32 // optional 0xRRGGBB accent for Badge
	Text       string
	Verbatim   bool    // User text that cannot carry a platform tag or UI translation.
	Color      uint32  // optional 0xRRGGBB accent for Text; 0 or 0xffffff uses pal.text
	GiftName   string  // gift title for liveChatGift
	GiftNum    int     // gift count for liveChatGift
	Price      float64 // SuperChat amount in CNY (0 when omitted)
}

// liveChatDrawerSpec configures a reusable live interaction sidebar shared across
// live streaming platforms.
type liveChatDrawerSpec struct {
	Images              *images
	Key                 string
	Width               float32
	Header              func() // optional custom header (e.g. theater anchor bar)
	Title               string
	TranslateCell       *liveCell        // optional MyLive owner for local translation
	Platform            livepkg.Platform // one source per drawer, including detached rooms
	Connected           bool
	StatusText          string
	OnlineLabel         string // optional popularity / online viewer label
	OnClose             func()
	CloseLabel          string
	List                *ui.ListState
	Items               []liveChatItem
	EmptyOnlineText     string
	EmptyConnectingText string
	// SubHeader, when set, is a row under the header: MyLive's #1–#4, which
	// put the chat on another cell.
	SubHeader func()

	// Bottom composer bar: active when OnSend != nil, Draft != nil, and
	// (CanSend == nil || CanSend()). When inactive, renders ReadOnlyHint if
	// non-empty, or hides the bottom bar completely.
	CanSend      func() bool
	OnSend       func()
	Draft        *string
	Input        *ui.Handle
	Sending      bool
	Placeholder  string
	ReadOnlyHint string
	// ReadOnlyAction, with its label, is a button at the read-only hint's
	// right: 去登录 where signing in lets the chat send.
	ReadOnlyAction      func()
	ReadOnlyActionLabel string
}

// A small, stable palette keeps a speaker recognizable as messages scroll.
// The two columns are paired for light and dark room backgrounds.
var liveChatNames = [...][2]ui.Color{
	{ui.Hex("#12618c"), ui.Hex("#82d3ff")},
	{ui.Hex("#00735e"), ui.Hex("#64ddba")},
	{ui.Hex("#6743ad"), ui.Hex("#c6acff")},
	{ui.Hex("#a13965"), ui.Hex("#ffa4ca")},
	{ui.Hex("#3659ad"), ui.Hex("#9ebdff")},
}

func liveChatNameInk(user string) ui.Color {
	pair := liveChatNames[crc32.ChecksumIEEE([]byte(user))%uint32(len(liveChatNames))]
	return onOff(pal.dark, pair[1], pair[0])
}

func chatLuminance(c ui.Color) float64 {
	linear := func(channel uint8) float64 {
		v := float64(channel) / 255
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*linear(c.R) + 0.7152*linear(c.G) + 0.0722*linear(c.B)
}

func liveChatRGB(rgb uint32, fallback ui.Color) ui.Color {
	c := normalizeDanmakuColor(rgb)
	if c == 0 {
		return fallback
	}
	// Colors intended for video (e.g. yellow) can disappear on a white
	// drawer. Keep the hue and adjust only low-contrast custom ink.
	ink := ui.RGB(uint8(c>>16), uint8(c>>8), uint8(c))
	bg := chatLuminance(pal.raised) + 0.05
	for range 4 {
		fg := chatLuminance(ink) + 0.05
		if max(bg, fg) >= 4.5*min(bg, fg) {
			return ink
		}
		ink = ink.Mix(pal.strong, 0.25)
	}
	return ink
}

func (a *app) liveChatDrawer(c *ui.Context, spec liveChatDrawerSpec) {
	key := spec.Key
	if key == "" {
		key = "live-chat-drawer"
	}
	width := spec.Width
	if width <= 0 {
		width = 332
	}
	a.panelWidth(ui.Column(c.Key(key)), width).Radius(8).Clip().Background(pal.raised).Border(1, pal.cardBorder).Children(func() {
		if spec.Header != nil {
			spec.Header()
		} else {
			title := spec.Title
			if title == "" {
				title = "直播互动"
			}
			dotColor := pal.faint
			statusText := "连接中…"
			if spec.Connected {
				dotColor = ui.Hex("#59ca73")
				statusText = "弹幕已连接"
			}
			if spec.StatusText != "" {
				statusText = spec.StatusText
			}
			closeLabel := spec.CloseLabel
			if closeLabel == "" {
				closeLabel = "收起互动栏"
			}
			ui.Row(c.Key(key + "-head")).Height(onOff(spec.TranslateCell != nil, float32(54), 44)).PaddingX(12).Gap(8).AlignItems(ui.Center).Children(func() {
				if spec.Platform != "" {
					name := tl(livePlatformLabel(spec.Platform))
					livePlatformBadge(c, spec.Platform, 16).Label(rawStr(name)).Tooltip(rawStr(name))
				}
				if spec.TranslateCell != nil {
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Text(c, tl(title)).FontSize(13).FontWeight(boldWeight(650)).TextColor(pal.strong).SingleLine().Tooltip(tl(title))
						ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
							ui.Box(c).Size(6, 6).Radius(3).Background(dotColor).Shrink(0)
							ui.Text(c, tl(statusText)).FontSize(11).TextColor(pal.muted).SingleLine().Shrink(1).MinWidth(0).Tooltip(tl(statusText))
						})
					})
				} else {
					ui.Text(c, tl(title)).FontSize(14).FontWeight(boldWeight(700)).TextColor(pal.strong).SingleLine().Shrink(1).MinWidth(0)
					ui.Box(c).Size(6, 6).Radius(3).Background(dotColor).Shrink(0)
					ui.Text(c, tl(statusText)).FontSize(11.5).TextColor(pal.muted).SingleLine().Shrink(0)
				}
				if spec.OnlineLabel != "" {
					ui.Text(c, tl(spec.OnlineLabel)).FontSize(11.5).TextColor(pal.faint).SingleLine()
				}
				if spec.TranslateCell == nil {
					ui.Spacer(c)
				}
				if spec.TranslateCell != nil {
					a.liveChatTranslationToggle(c, key)
				}
				if spec.OnClose != nil {
					if iconButton(c.Key(key+"-close"), iconClose, 14, pal.muted, closeLabel).Shrink(0).Clicked() {
						spec.OnClose()
					}
				}
			})
		}
		if spec.SubHeader != nil {
			spec.SubHeader()
		}
		ui.Box(c).Height(1).Background(pal.hairline)

		a.liveChatBody(c, key, spec)
	})
}

// liveChatBody is the drawer under its header: the lines, which follow the
// newest, and the composer or the read-only hint.
func (a *app) liveChatBody(c *ui.Context, key string, spec liveChatDrawerSpec) {
	if a.liveHideGifts { // 屏蔽直播礼物消息 (#1137)
		spec.Items = slices.DeleteFunc(slices.Clone(spec.Items), func(m liveChatItem) bool { return m.Kind == liveChatGift })
	}
	var translations map[string]string
	if a.liveChatTranslate && spec.TranslateCell != nil && spec.List != nil {
		translations = a.liveChatTranslations(c, key, spec)
	}
	if len(spec.Items) == 0 || spec.List == nil {
		emptyOnline := spec.EmptyOnlineText
		if emptyOnline == "" {
			emptyOnline = "等待直播间实时弹幕…"
		}
		emptyConnecting := spec.EmptyConnectingText
		if emptyConnecting == "" {
			emptyConnecting = "正在连接直播弹幕服务器…"
		}
		ui.Column(c).Grow(1).Center().Padding(20).Children(func() {
			ui.Text(c, tl(onOff(spec.Connected, emptyOnline, emptyConnecting))).FontSize(12.5).TextColor(pal.faint)
		})
	} else {
		items := spec.Items
		spec.List.FollowEnd = true
		spec.List.KeepOffset = false
		spec.List.Key = func(row int) any {
			if row >= 0 && row < len(items) && items[row].Key != nil {
				return items[row].Key
			}
			return row
		}
		ui.List(c.Key(key+"-list"), spec.List, len(items), func(row int) {
			item := items[row]
			var translated string
			if translations != nil {
				body := liveChatBody(item)
				var known bool
				if translated, known = translations[body]; !known {
					translated = liveChatReactionTranslation(body)
				}
			}
			liveChatRow(c, spec.Images, spec.Platform, item, translated)
		}).Grow(1)
	}

	canSend := spec.OnSend != nil && spec.Draft != nil && (spec.CanSend == nil || spec.CanSend())
	switch {
	case canSend:
		placeholder := spec.Placeholder
		if placeholder == "" {
			placeholder = "发一条直播弹幕…"
		}
		ui.Box(c).Height(1).Background(pal.hairline)
		ui.Row(c.Key(key+"-composer")).Padding(10, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Grow(1).MinWidth(0).Height(34).Radius(6).Clip().Background(pal.searchTint).Border(1, pal.searchBorder).AlignItems(ui.Center).Children(func() {
				in := ui.TextInputBase(c.Key(key+"-input"), spec.Draft).Grow(1).MinWidth(0).
					Padding(0, 8, 0, 10).Placeholder(tl(placeholder)).FontSize(12.5).Label(tl("直播弹幕输入框"))
				if spec.Input != nil {
					in.Bind(spec.Input)
				}
				if in.Submitted() {
					spec.OnSend()
				}
			})
			disabled := spec.Sending || strings.TrimSpace(*spec.Draft) == ""
			sendBtn := ui.ButtonBase(c.Key(key + "-send")).Height(34).PaddingX(14).Radius(6).Center().
				FocusRing(false).Disabled(disabled).Label(tl("发送"))
			if disabled {
				sendBtn.Background(pal.accent.Alpha(0.45))
			} else {
				sendBtn.Background(onOff(sendBtn.Hovered(), pal.accent.Alpha(0.88), pal.accent))
			}
			sendBtn.Children(func() {
				ui.Text(c, tl(onOff(spec.Sending, "…", "发送"))).FontSize(12.5).FontWeight(boldWeight(600)).TextColor(white).SingleLine()
			})
			if sendBtn.Clicked() {
				spec.OnSend()
			}
		})
	case spec.ReadOnlyHint != "":
		ui.Box(c).Height(1).Background(pal.hairline)
		ui.Row(c.Key(key + "-readonly")).Height(42).PaddingX(14).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl(spec.ReadOnlyHint)).FontSize(12).TextColor(pal.faint).SingleLine().Shrink(1).MinWidth(0)
			if spec.ReadOnlyAction != nil {
				ui.Spacer(c)
				if ui.Button(c.Key(key+"-readonly-act"), tl(spec.ReadOnlyActionLabel)).Clicked() {
					spec.ReadOnlyAction()
				}
			}
		})
	}
}

func liveChatInitial(c *ui.Context, name string, ink ui.Color) {
	ui.Box(c).Size(chatAvatarSize, chatAvatarSize).Radius(chatAvatarSize/2).Shrink(0).Center().Border(1, ink.Alpha(.36)).Background(ink.Alpha(onOff(pal.dark, float32(.13), .07))).Children(func() {
		for _, r := range name {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				rawText(c, string(unicode.ToUpper(r))).FontSize(12).FontWeight(boldWeight(700)).TextColor(ink).SingleLine()
				return
			}
		}
		ui.Icon(c, iconUser).Size(12, 12).TextColor(ink)
	})
}

func liveChatRow(c *ui.Context, im *images, platform livepkg.Platform, m liveChatItem, translated string) {
	kind := m.Kind
	body := m.Text
	if !m.Verbatim && kind == liveChatMessage && strings.HasPrefix(body, "[SC]") {
		kind = liveChatSuperChat
		if trimmed := strings.TrimSpace(strings.TrimPrefix(body, "[SC]")); trimmed != "" {
			body = trimmed
		}
	}
	ui.Box(c).Padding(4, 14).Children(func() {
		switch kind {
		case liveChatSuperChat:
			scColor := ui.Hex("#ffb020")
			tag := "[SC]"
			switch {
			case m.Price > 0:
				tag = "SC " + livepkg.FormatSuperChatPrice(m.Price)
			case m.Badge != "":
				tag = m.Badge
			}
			ui.Column(c).Padding(8, 10).Gap(3).Radius(8).Background(scColor.Alpha(0.18)).Border(1, scColor.Alpha(0.5)).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					if m.User != "" {
						var avatar string
						if m.Author != nil {
							avatar = m.Author.Avatar
						}
						liveChatPortrait(c, im, platform, avatar, m.User, liveChatNameInk(m.User))
					}
					ui.Text(c, tl(m.User)).FontSize(12).FontWeight(boldWeight(700)).TextColor(pal.strong).SingleLine().Grow(1)
					ui.Text(c, tl(tag)).FontSize(11).FontWeight(boldWeight(700)).TextColor(scColor).SingleLine()
				})
				ui.Text(c, tl(body)).FontSize(12.5).TextColor(pal.text).MaxLines(4).Selectable().ContextMenu(commentCopyMenu(c, m.User, body))
				liveChatTranslationLine(c, m.User, translated)
			})
		case liveChatGift:
			notice := body
			if notice == "" {
				notice = fmt.Sprintf("%s 投喂了 %s ×%d", m.User, m.GiftName, max(1, m.GiftNum))
			}
			ui.Row(c).Padding(5, 8).Radius(6).Background(pal.accent.Alpha(0.12)).Children(func() {
				ui.Text(c, tl(notice)).FontSize(12).FontWeight(boldWeight(600)).TextColor(pal.accent).MaxLines(2).Selectable()
			})
		case liveChatNotice:
			ui.Text(c, tl(strings.TrimSpace(m.User+" "+body))).FontSize(11.5).TextColor(pal.faint).MaxLines(2)
		default:
			liveChatComment(c, im, platform, m, translated)
		}
	})
}

// Keep a single-line byline above the body. A long alias can ellipsize
// without taking any of the message's four lines or changing what copies.
func liveChatComment(c *ui.Context, im *images, platform livepkg.Platform, m liveChatItem, translated string) {
	ink := liveChatRGB(m.UserColor, liveChatNameInk(m.User))
	menu := commentCopyMenu(c, m.User, m.Text)
	var label strings.Builder
	var author livepkg.ChatAuthor
	if m.Author != nil {
		author = *m.Author
	}
	byline, icons, _ := chatBadgePrefix(c, im, author.Badges, &label)
	if m.Badge != "" {
		badge := tl(m.Badge)
		color := liveChatRGB(m.BadgeColor, ink)
		byline = append(byline, ui.Span{
			Text: badge, Size: 11, Weight: boldWeight(700), Color: color,
			Background: color.Alpha(0.12), Radius: 4, PaddingX: 4, PaddingY: 1,
		}, ui.Span{Text: " "})
		label.WriteString(badge)
		label.WriteByte(' ')
	}
	if m.User != "" {
		byline = append(byline, ui.Span{Text: m.User, Color: ink, Weight: boldWeight(700)})
		label.WriteString(m.User)
		label.WriteString("：")
	}
	label.WriteString(m.Text)
	ui.Row(c).Gap(8).AlignItems(ui.Start).Label(rawStr(label.String())).Children(func() {
		if m.User != "" {
			liveChatPortrait(c, im, platform, author.Avatar, m.User, ink)
		}
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(1).Children(func() {
			if len(byline) != 0 {
				ui.RichText(c, byline...).FontSize(12).SingleLine().Selectable().ContextMenu(menu).DrawObjects(func(p *ui.Painter, at int, r ui.Rect) { drawChatIcon(p, icons, at, r) })
			}
			rawText(c, m.Text).FontSize(13).LineHeight(1.42).TextColor(liveChatRGB(m.Color, pal.text)).
				MaxLines(4).Selectable().ContextMenu(menu)
			liveChatTranslationLine(c, m.User, translated)
		})
	})
}
