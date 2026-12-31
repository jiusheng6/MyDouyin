package app

import (
	"fmt"
	"html"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

// A plugin chapter's Markdown (#1786): the subset of GitHub's that READMEs and
// articles use, parsed once into blocks and drawn as native text.

type mdKind int

const (
	mdParagraph mdKind = iota
	mdHeading
	mdCode
	mdList
	mdQuote
	mdTable
	mdRule
)

type mdBlock struct {
	kind  mdKind
	level int          // of a heading
	text  []mdSpan     // of a heading or paragraph
	code  string       // of a code block
	alert string       // "NOTE"… of a quote that is a GitHub alert
	kids  []mdBlock    // of a quote
	items []mdItem     // of a list
	rows  [][][]mdSpan // of a table, the header first
	align []ui.Align   // of a table's columns
}

type mdItem struct {
	marker  string // "•" or "3."
	task    bool
	checked bool
	blocks  []mdBlock
}

type mdSpan struct {
	text                       string
	bold, italic, strike, code bool
	href                       string // an http(s) address
	img                        string // the address of a picture, whose alt is text
}

var (
	mdHeadingLine = regexp.MustCompile(`^(#{1,6})(?:[ \t]+(.*?))?(?:[ \t]+#+)?[ \t]*$`)
	mdUnderline   = regexp.MustCompile(`^ {0,3}(=+|-+) *$`)
	mdRuleLine    = regexp.MustCompile(`^(?:(?:\*[ \t]*){3,}|(?:-[ \t]*){3,}|(?:_[ \t]*){3,})$`)
	mdItemLine    = regexp.MustCompile(`^([ \t]*)([-*+]|\d{1,9}[.)])([ \t]+|$)`)
	mdTaskMark    = regexp.MustCompile(`^\[([ xX])\][ \t]+`)
	mdAlertLine   = regexp.MustCompile(`^\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\][ \t]*$`)
	mdTableRule   = regexp.MustCompile(`^\|?[ \t]*:?-+:?[ \t]*(?:\|[ \t]*:?-+:?[ \t]*)*\|?$`)
	mdRefLine     = regexp.MustCompile(`(?m)^ {0,3}\[([^\]\n]+)\]:[ \t]*<?([^\s>]+)>?.*$`)

	// Code comes first, so that the tags in it stay.
	mdHTML = regexp.MustCompile("(?ims)(^[ \\t]*```.*?(?:^[ \\t]*```|\\z)|^[ \\t]*~~~.*?(?:^[ \\t]*~~~|\\z)|`+[^`\\n]+`+)" +
		`|<!--.*?(?:-->|\z)|<script\b.*?(?:</script>|\z)|<style\b.*?(?:</style>|\z)` +
		`|<a\b[^>]*?\bhref="([^"]*)"[^>]*>(.*?)</a>|<h([1-6])\b[^>]*>(.*?)</h[1-6]>|</?[a-z][a-z0-9-]*(?:\s[^>]*)?/?>`)
	mdImgSrc = regexp.MustCompile(`(?i)\bsrc="([^"]*)"`)
	mdImgAlt = regexp.MustCompile(`(?i)\balt="([^"]*)"`)
)

// mdStripHTML turns the HTML that READMEs write links, pictures and titles in
// into Markdown, and drops every other tag; scripts and styles go whole.
func mdStripHTML(src string) string {
	return mdHTML.ReplaceAllStringFunc(src, func(m string) string {
		g := mdHTML.FindStringSubmatch(m)
		tag := strings.ToLower(m)
		switch {
		case g[1] != "":
			return m
		case g[2] != "":
			return "[" + strings.TrimSpace(mdStripHTML(g[3])) + "](" + g[2] + ")"
		case g[4] != "":
			return "\n\n" + strings.Repeat("#", int(g[4][0]-'0')) + " " + strings.Join(strings.Fields(mdStripHTML(g[5])), " ") + "\n\n"
		case strings.HasPrefix(tag, "<img"):
			if s := mdImgSrc.FindStringSubmatch(m); s != nil {
				alt := ""
				if t := mdImgAlt.FindStringSubmatch(m); t != nil {
					alt = t[1]
				}
				return "![" + alt + "](" + s[1] + ")"
			}
		case strings.HasPrefix(tag, "<br"):
			return "\\\n"
		case strings.HasPrefix(tag, "</p"), strings.HasPrefix(tag, "</div"):
			return "\n\n"
		}
		return ""
	})
}

type mdParser struct{ refs map[string]string }

func parseMarkdown(src string) []mdBlock {
	src = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\t", "    ").Replace(src)
	src = mdStripHTML(src)
	p := mdParser{refs: map[string]string{}}
	for _, m := range mdRefLine.FindAllStringSubmatch(src, -1) {
		p.refs[strings.ToLower(m[1])] = m[2]
	}
	return p.blocks(strings.Split(src, "\n"), 0)
}

func mdIndent(s string) int { return len(s) - len(strings.TrimLeft(s, " ")) }

func mdFence(line string) string {
	t := strings.TrimSpace(line)
	for _, mark := range []string{"`", "~"} {
		if n := len(t) - len(strings.TrimLeft(t, mark)); n >= 3 && !(mark == "`" && strings.Contains(t[n:], "`")) {
			return t[:n]
		}
	}
	return ""
}

func mdTableAt(lines []string, i int) bool {
	return i+1 < len(lines) && strings.Contains(lines[i], "|") && strings.Contains(lines[i+1], "-") &&
		mdTableRule.MatchString(strings.TrimSpace(lines[i+1])) &&
		len(mdCells(lines[i])) == len(mdCells(lines[i+1]))
}

// mdStarts tells whether lines[i] begins a block, which ends a paragraph.
func mdStarts(lines []string, i int) bool {
	t := strings.TrimSpace(lines[i])
	return t == "" || mdFence(t) != "" || t[0] == '>' || mdHeadingLine.MatchString(t) || mdRuleLine.MatchString(t) ||
		mdItemLine.MatchString(t) || mdTableAt(lines, i)
}

func (p mdParser) blocks(lines []string, depth int) (out []mdBlock) {
	for i := 0; i < len(lines); {
		t := strings.TrimSpace(lines[i])
		nest := depth < 8
		switch {
		case t == "" || mdRefLine.MatchString(lines[i]):
			i++
		case mdFence(t) != "":
			fence, indent := mdFence(t), mdIndent(lines[i])
			var code []string
			for i++; i < len(lines); i++ {
				if end := strings.TrimSpace(lines[i]); strings.HasPrefix(end, fence) && strings.Trim(end, fence[:1]) == "" {
					i++
					break
				}
				code = append(code, lines[i][min(indent, mdIndent(lines[i])):])
			}
			out = append(out, mdBlock{kind: mdCode, code: strings.Join(code, "\n")})
		case mdHeadingLine.MatchString(t):
			m := mdHeadingLine.FindStringSubmatch(t)
			out = append(out, mdBlock{kind: mdHeading, level: len(m[1]), text: p.inline(m[2], mdSpan{bold: true})})
			i++
		case mdRuleLine.MatchString(t):
			out = append(out, mdBlock{kind: mdRule})
			i++
		case t[0] == '>' && nest:
			var body []string
			for ; i < len(lines); i++ {
				t := strings.TrimSpace(lines[i])
				if rest, ok := strings.CutPrefix(t, ">"); ok {
					body = append(body, strings.TrimPrefix(rest, " "))
				} else if mdStarts(lines, i) {
					break
				} else {
					body = append(body, t)
				}
			}
			b := mdBlock{kind: mdQuote}
			if m := mdAlertLine.FindStringSubmatch(strings.TrimSpace(body[0])); m != nil {
				b.alert, body = m[1], body[1:]
			}
			b.kids = p.blocks(body, depth+1)
			out = append(out, b)
		case mdItemLine.MatchString(lines[i]) && nest:
			var b mdBlock
			b, i = p.list(lines, i, depth)
			out = append(out, b)
		case mdTableAt(lines, i):
			b := mdBlock{kind: mdTable}
			for _, cell := range mdCells(lines[i+1]) {
				b.align = append(b.align, onOff(strings.HasSuffix(cell, ":"), onOff(cell[0] == ':', ui.Center, ui.End), ui.Start))
			}
			for j := i; j < len(lines) && (j == i || strings.Contains(lines[j], "|")); j++ {
				if j == i+1 {
					continue
				}
				cells := mdCells(lines[j])
				row := make([][]mdSpan, len(b.align))
				for k := range row {
					if k < len(cells) {
						row[k] = p.inline(cells[k], mdSpan{bold: j == i})
					}
				}
				b.rows = append(b.rows, row)
			}
			i += len(b.rows) + 1
			out = append(out, b)
		default:
			var text strings.Builder
			level := 0
			for first := true; i < len(lines); i++ {
				if m := mdUnderline.FindStringSubmatch(lines[i]); m != nil && !first {
					level = onOff(m[1][0] == '=', 1, 2)
					i++
					break
				}
				if !first && mdStarts(lines, i) {
					break
				}
				line := strings.TrimLeft(lines[i], " ")
				if !first {
					text.WriteByte('\n')
				}
				first = false
				if hard := strings.TrimRight(line, " "); len(line)-len(hard) >= 2 {
					line = hard + "\\"
				}
				text.WriteString(line)
			}
			b := mdBlock{text: p.inline(strings.TrimRight(text.String(), " \\\n"), mdSpan{bold: level > 0})}
			if level > 0 {
				b.kind, b.level = mdHeading, level
			}
			out = append(out, b)
		}
	}
	return out
}

func (p mdParser) list(lines []string, i, depth int) (mdBlock, int) {
	b := mdBlock{kind: mdList}
	base := mdIndent(lines[i])
	ordered := func(m []string) bool { return len(m[2]) > 1 }
	first := mdItemLine.FindStringSubmatch(lines[i])
	for i < len(lines) {
		m := mdItemLine.FindStringSubmatch(lines[i])
		if m == nil || mdIndent(lines[i]) > base+3 || mdIndent(lines[i]) < base || ordered(m) != ordered(first) || mdRuleLine.MatchString(strings.TrimSpace(lines[i])) {
			break
		}
		item := mdItem{marker: "•"}
		if ordered(m) {
			item.marker = m[2]
		}
		rest := lines[i][len(m[0]):]
		if t := mdTaskMark.FindStringSubmatch(rest); t != nil {
			item.task, item.checked = true, t[1] != " "
			rest = rest[len(t[0]):]
		}
		// What is indented past the marker is the item's, as is a line that
		// goes on with its paragraph.
		body, inner := []string{rest}, len(m[1])+len(m[2])+1
		for i++; i < len(lines); i++ {
			blank := strings.TrimSpace(lines[i]) == ""
			switch {
			case blank:
				body = append(body, "")
				continue
			case mdIndent(lines[i]) >= inner:
				body = append(body, lines[i][inner:])
				continue
			case body[len(body)-1] != "" && !mdStarts(lines, i):
				body = append(body, strings.TrimSpace(lines[i]))
				continue
			}
			break
		}
		item.blocks = p.blocks(body, depth+1)
		b.items = append(b.items, item)
	}
	return b, i
}

// mdCells splits a table's row at the bars that are not escaped or in code.
func mdCells(line string) []string {
	line = strings.TrimSpace(line)
	line = strings.TrimPrefix(line, "|")
	if strings.HasSuffix(line, "|") && !strings.HasSuffix(line, `\|`) {
		line = line[:len(line)-1]
	}
	var out []string
	var cell strings.Builder
	code := false
	for i := 0; i < len(line); i++ {
		switch {
		case line[i] == '\\' && i+1 < len(line) && line[i+1] == '|':
			cell.WriteByte('|')
			i++
		case line[i] == '|' && !code:
			out = append(out, strings.TrimSpace(cell.String()))
			cell.Reset()
		default:
			if line[i] == '`' {
				code = !code
			}
			cell.WriteByte(line[i])
		}
	}
	return append(out, strings.TrimSpace(cell.String()))
}

func mdWebURL(raw string) string {
	raw = html.UnescapeString(strings.TrimSpace(raw))
	if low := strings.ToLower(raw); strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") {
		return raw
	}
	return ""
}

// target reads what follows the "]" of a link or picture labelled label:
// (address "title"), [name] or nothing, and how long it is.
func (p mdParser) target(s, label string) (string, int, bool) {
	if strings.HasPrefix(s, "(") {
		depth := 0
		for i := 0; i < len(s) && s[i] != '\n'; i++ {
			switch s[i] {
			case '(':
				depth++
			case ')':
				if depth--; depth == 0 {
					addr, _, _ := strings.Cut(strings.TrimSpace(s[1:i]), " ")
					return strings.Trim(addr, "<>"), i + 1, true
				}
			}
		}
		return "", 0, false
	}
	n := 0
	if strings.HasPrefix(s, "[") {
		if end := strings.IndexByte(s, ']'); end > 0 {
			n = end + 1
			if end > 1 {
				label = s[1:end]
			}
		}
	}
	addr, ok := p.refs[strings.ToLower(label)]
	return addr, n, ok
}

// inline reads the styles, links and pictures in s, whose text has the style st.
func (p mdParser) inline(s string, st mdSpan) (out []mdSpan) {
	var text strings.Builder
	flush := func() {
		if text.Len() > 0 {
			sp := st
			sp.text = html.UnescapeString(text.String())
			out = append(out, sp)
			text.Reset()
		}
	}
	unclosed := map[string]bool{}
	wordAt := func(i int) bool {
		r, _ := utf8.DecodeRuneInString(s[i:])
		return unicode.IsLetter(r) || unicode.IsDigit(r)
	}
	spaceAt := func(i int) bool { return i >= len(s) || s[i] == ' ' || s[i] == '\n' }
	// closer finds where the style mark opened before from ends.
	closer := func(mark string, from int) int {
		if spaceAt(from) || unclosed[mark] {
			return -1
		}
		for i := from + 1; i+len(mark) <= len(s); i++ {
			if s[i-1] != '\\' && strings.HasPrefix(s[i:], mark) && !spaceAt(i-1) &&
				(mark[0] != '_' || i+len(mark) == len(s) || !wordAt(i+len(mark))) &&
				(len(mark) > 1 || s[i-1] != mark[0] && (i+1 == len(s) || s[i+1] != mark[0])) {
				return i
			}
		}
		unclosed[mark] = true
		return -1
	}
next:
	for i := 0; i < len(s); {
		switch ch := s[i]; {
		case ch == '\\' && i+1 < len(s) && (s[i+1] == '\n' || strings.IndexByte("\\`*_{}[]()#+-.!|~<>", s[i+1]) >= 0):
			text.WriteByte(s[i+1])
			i += 2
			continue
		case ch == '\n':
			text.WriteByte(' ')
			i++
			continue
		case ch == '`':
			n := len(s[i:]) - len(strings.TrimLeft(s[i:], "`"))
			mark := s[i : i+n]
			if end := strings.Index(s[i+n:], mark); end >= 0 {
				flush()
				sp := st
				sp.code, sp.text = true, strings.ReplaceAll(s[i+n:i+n+end], "\n", " ")
				if inner := strings.TrimSpace(sp.text); strings.Contains(inner, "`") {
					sp.text = inner
				}
				out = append(out, sp)
				i += n + end + n
			} else {
				text.WriteString(mark)
				i += n
			}
			continue
		case ch == '[' || ch == '!' && strings.HasPrefix(s[i+1:], "["):
			open := i + strings.IndexByte(s[i:], '[')
			depth, end := 0, -1
			for j := open; j < len(s) && end < 0; j++ {
				switch s[j] {
				case '\\':
					j++
				case '[':
					depth++
				case ']':
					if depth--; depth == 0 {
						end = j
					}
				}
			}
			if end < 0 {
				break
			}
			label := s[open+1 : end]
			addr, n, ok := p.target(s[end+1:], label)
			if !ok {
				break
			}
			flush()
			sp := st
			if ch == '!' {
				sp.text, sp.img = html.UnescapeString(label), mdWebURL(addr)
				out = append(out, sp)
			} else {
				sp.href = mdWebURL(addr)
				out = append(out, p.inline(label, sp)...)
			}
			i = end + 1 + n
			continue
		case ch == '*' || ch == '_' || ch == '~':
			if ch == '_' && i > 0 && s[i-1] < utf8.RuneSelf && wordAt(i-1) {
				break
			}
			for _, mark := range []string{strings.Repeat(string(ch), 3), strings.Repeat(string(ch), 2), string(ch)} {
				if ch == '~' && len(mark) != 2 || !strings.HasPrefix(s[i:], mark) {
					continue
				}
				if end := closer(mark, i+len(mark)); end >= 0 {
					flush()
					sp := st
					sp.strike = st.strike || ch == '~'
					sp.bold = st.bold || ch != '~' && len(mark) >= 2
					sp.italic = st.italic || len(mark)%2 == 1
					out = append(out, p.inline(s[i+len(mark):end], sp)...)
					i = end + len(mark)
					continue next
				}
			}
			n := len(s[i:]) - len(strings.TrimLeft(s[i:], string(ch)))
			text.WriteString(s[i : i+n])
			i += n
			continue
		case ch == '<' || ch == 'h' && st.href == "":
			at := i + onOff(ch == '<', 1, 0)
			if m := webURLPattern.FindStringIndex(s[at:]); strings.HasPrefix(s[at:], "http") && m != nil && m[0] == 0 {
				link := strings.TrimRight(s[at:at+m[1]], ".,;:!?)]'\">*")
				i = at + len(link)
				if ch == '<' && strings.HasPrefix(s[i:], ">") {
					i++
				}
				flush()
				sp := st
				sp.text, sp.href = link, mdWebURL(link)
				out = append(out, sp)
				continue
			}
		}
		text.WriteByte(s[i])
		i++
	}
	flush()
	return out
}

// mdImages lists the pictures of blocks in reading order, for the viewer.
func mdImages(blocks []mdBlock) (urls []string) {
	spans := func(text []mdSpan) {
		for _, sp := range text {
			if sp.img != "" {
				urls = append(urls, sp.img)
			}
		}
	}
	for _, b := range blocks {
		spans(b.text)
		urls = append(urls, mdImages(b.kids)...)
		for _, it := range b.items {
			urls = append(urls, mdImages(it.blocks)...)
		}
		for _, row := range b.rows {
			for _, cell := range row {
				spans(cell)
			}
		}
	}
	return urls
}

type mdView struct {
	a      *app
	c      *ui.Context
	p      *pluginApp
	scale  float32
	images []string
}

type mdDoc struct {
	blocks []mdBlock
	images []string
}

// pluginMarkdown shows the Markdown src of a chapter, width wide.
func (a *app) pluginMarkdown(c *ui.Context, p *pluginApp, key, src string, width float32) {
	s := p.uiScale()
	body := ui.Column(c.Key(key + ":body")).FillWidth().Gap(tlPx(12, s)).Selectable()
	doc := ui.Local(body, src, func() mdDoc {
		blocks := parseMarkdown(src)
		return mdDoc{blocks, mdImages(blocks)}
	})
	body.Children(func() {
		v := mdView{a: a, c: c, p: p, scale: s, images: doc.images}
		v.blocks(doc.blocks, key, width)
	})
}

func (v mdView) blocks(blocks []mdBlock, key string, width float32) {
	for i, b := range blocks {
		v.block(b, fmt.Sprintf("%s:%d", key, i), width)
	}
}

func (v mdView) block(b mdBlock, key string, width float32) {
	c, s := v.c, v.scale
	switch b.kind {
	case mdHeading:
		size := tlFont([]float32{24, 20.5, 18, 16.5, 15, 14}[b.level-1], s)
		v.text(b.text, key, size, width, ui.Start)
	case mdParagraph:
		v.text(b.text, key, tlFont(15, s), width, ui.Start)
	case mdRule:
		ui.Box(c).Height(1).FillWidth().Background(pal.hairline)
	case mdCode:
		ui.ScrollHorizontal(c.Key(key)).FillWidth().Radius(8).Background(pal.hover).Children(func() {
			rawText(c, b.code).Font("monospace").FontSize(tlFont(13, s)).LineHeight(1.55).TextColor(pal.text).Padding(tlPx(10, s), tlPx(14, s))
		})
	case mdQuote:
		title, ink := mdAlert(b.alert)
		ui.Row(c.Key(key)).FillWidth().AlignItems(ui.Stretch).Gap(tlPx(12, s)).Children(func() {
			ui.Box(c).Width(3).Shrink(0).Radius(1.5).Background(ink)
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(tlPx(8, s)).Children(func() {
				if title != "" {
					ui.Text(c, tl(title)).FontSize(tlFont(14, s)).FontWeight(boldWeight(700)).TextColor(ink)
				}
				v.blocks(b.kids, key, width-3-tlPx(12, s))
			})
		})
	case mdList:
		markW := tlPx(22, s)
		if last := b.items[len(b.items)-1].marker; len(last) > 2 && last != "•" {
			markW = tlPx(10+8*float32(len(last)), s)
		}
		ui.Column(c.Key(key)).FillWidth().Gap(tlPx(5, s)).Children(func() {
			for i, it := range b.items {
				ui.Row(c).FillWidth().AlignItems(ui.Start).Children(func() {
					line := tlFont(15, s) * mdLineHeight
					ui.Row(c).Width(markW).Height(line).Shrink(0).AlignItems(ui.Center).Children(func() {
						if !it.task {
							rawText(c, it.marker).FontSize(tlFont(15, s)).TextColor(pal.muted).SingleLine()
							return
						}
						side := tlPx(14, s)
						ui.Box(c).Size(side, side).Radius(3).Center().Border(1, onOff(it.checked, pal.accent, pal.faint)).
							Background(onOff(it.checked, pal.accent, ui.Color{})).Children(func() {
							if it.checked {
								ui.Icon(c, iconCheck).Size(side-4, side-4).TextColor(white)
							}
						})
					})
					ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(tlPx(5, s)).Children(func() {
						v.blocks(it.blocks, fmt.Sprintf("%s:%d", key, i), width-markW)
					})
				})
			}
		})
	case mdTable:
		v.table(b, key, width)
	}
}

const mdLineHeight = 1.7

func mdAlert(kind string) (title string, ink ui.Color) {
	switch kind {
	case "NOTE":
		return "说明", ui.Hex("#2f81f7")
	case "TIP":
		return "提示", ui.Hex("#2da44e")
	case "IMPORTANT":
		return "重要", ui.Hex("#8957e5")
	case "WARNING":
		return "警告", ui.Hex("#bf8700")
	case "CAUTION":
		return "当心", pal.danger
	}
	return "", pal.faint
}

// table shares width among the columns by their longest cell; with too many
// to fit it scrolls sideways.
func (v mdView) table(b mdBlock, key string, width float32) {
	c, s := v.c, v.scale
	want := make([]float32, len(b.align))
	var sum float32
	for k := range want {
		n := 0
		for _, row := range b.rows {
			w := 0
			for _, sp := range row[k] {
				for _, r := range sp.text {
					w += onOff(r < 0x2e80, 1, 2)
				}
			}
			n = max(n, w)
		}
		want[k] = tlPx(24+8*float32(min(n, 36)), s)
		sum += want[k]
	}
	if fit := width - 2; sum < fit {
		for k := range want {
			want[k] *= fit / sum
		}
	}
	ui.ScrollHorizontal(c.Key(key)).FillWidth().Radius(8).Border(1, pal.hairline).Children(func() {
		ui.Column(c).Children(func() {
			for i, row := range b.rows {
				if i > 0 {
					ui.Box(c).Height(1).FillWidth().Background(pal.hairline)
				}
				ui.Row(c).AlignItems(ui.Start).Background(onOff(i == 0, pal.hover, ui.Color{})).Children(func() {
					for k, cell := range row {
						ui.Column(c).Width(want[k]).Shrink(0).Padding(tlPx(7, s), tlPx(10, s)).Children(func() {
							v.text(cell, fmt.Sprintf("%s:%d:%d", key, i, k), tlFont(13.5, s), want[k]-tlPx(20, s), b.align[k])
						})
					}
				})
			}
		})
	})
}

// text shows spans as one paragraph, or, with pictures among them, as the runs
// of text and rows of pictures (badges) they make.
func (v mdView) text(spans []mdSpan, key string, size, width float32, align ui.Align) {
	if !slices.ContainsFunc(spans, func(sp mdSpan) bool { return sp.img != "" }) {
		v.paragraph(spans, key, size, align)
		return
	}
	for i := 0; i < len(spans); {
		j := i
		if spans[i].img == "" {
			for j < len(spans) && spans[j].img == "" {
				j++
			}
			v.paragraph(spans[i:j], fmt.Sprintf("%s:t%d", key, i), size, align)
			i = j
			continue
		}
		for j < len(spans) && (spans[j].img != "" || strings.TrimSpace(spans[j].text) == "") {
			j++
		}
		ui.Row(v.c.Key(fmt.Sprintf("%s:i%d", key, i))).FillWidth().Wrap().Gap(tlPx(6, v.scale)).Children(func() {
			for k, sp := range spans[i:j] {
				if sp.img != "" {
					v.a.pluginChapterImage(v.c, v.p, fmt.Sprintf("%s:img:%d", key, i+k), v.images, slices.Index(v.images, sp.img), 0, width)
				}
			}
		})
		i = j
	}
}

func (v mdView) paragraph(spans []mdSpan, key string, size float32, align ui.Align) {
	styled := func(run []mdSpan) []ui.Span {
		out := make([]ui.Span, len(run))
		for i, sp := range run {
			out[i] = ui.Span{Text: sp.text, Size: size, Italic: sp.italic, Strikethrough: sp.strike}
			if sp.bold {
				out[i].Weight = boldWeight(700)
			}
			if sp.code {
				out[i].Font, out[i].Size = "monospace", size*0.9
				out[i].Background, out[i].Radius, out[i].PaddingX = pal.hover, 4, 4
			}
		}
		return out
	}
	head := 0
	for head < len(spans) && spans[head].href == "" {
		head++
	}
	var label strings.Builder
	for _, sp := range spans {
		label.WriteString(sp.text)
	}
	if strings.TrimSpace(label.String()) == "" {
		return
	}
	el := ui.RichText(v.c.Key(key), styled(spans[:head])...).FontSize(size).LineHeight(mdLineHeight).TextColor(pal.text).TextAlign(align).
		Label(rawStr(label.String()))
	if head == len(spans) {
		return
	}
	el.Children(func() {
		for i := head; i < len(spans); {
			j := i
			for j < len(spans) && spans[j].href == spans[i].href {
				j++
			}
			run := styled(spans[i:j])
			if spans[i].href == "" {
				ui.RichText(v.c, run...)
			} else {
				link := ui.Link(v.c.Key(fmt.Sprintf("%s:a%d", key, i)), "", "").FontSize(size)
				ink := hoverLinkInk(feedBlueTextColor(), link.Hovered())
				link.TextColor(ink).DecorationColor(ink.Alpha(0.4)).Children(func() { ui.RichText(v.c, run...) })
				v.a.webLink(link, v.p.mode(), spans[i].href)
			}
			i = j
		}
	})
}
