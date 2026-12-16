package yt

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"

	"golang.org/x/net/html"
)

// The signing and metadata parsers look for literal markers anywhere in
// the page. When those markers are present, independently check that the
// identity comes from an actual script statement, not quoted page text.
// Keep the original signing configuration untouched.
func webPageStatus(page string, cfg map[string]any, docs ...map[string]any) webStatus {
	if cfg["INNERTUBE_CLIENT_VERSION"] != nil && strings.Contains(page, "ytcfg.set(") {
		cfg = nil
	}
	if strings.Contains(page, "ytInitialData = ") || strings.Contains(page, "ytInitialPlayerResponse = ") {
		docs = nil
	}
	s := webSessionStatus(cfg, docs...)
	z := html.NewTokenizer(strings.NewReader(page))
	var script bool
	templates := 0
	for {
		switch z.Next() {
		case html.ErrorToken:
			return s
		case html.StartTagToken:
			name, more := z.TagName()
			if string(name) == "template" {
				templates++
			}
			script = templates == 0 && string(name) == "script"
			for script && more {
				var key, value []byte
				key, value, more = z.TagAttr()
				switch string(key) {
				case "src":
					script = false
				case "type":
					mime, _, _ := strings.Cut(string(value), ";")
					switch strings.ToLower(strings.TrimSpace(mime)) {
					case "", "text/javascript", "application/javascript", "module":
					default:
						script = false
					}
				}
			}
		case html.TextToken:
			if script {
				s.readWebScript(z.Raw())
			}
		case html.EndTagToken:
			if name, _ := z.TagName(); templates > 0 && string(name) == "template" {
				templates--
			}
			script = false
		}
	}
}

// Only accept whole statements assigning YouTube's top-level objects.
// In particular a property named "loggedOut" anywhere in video metadata
// or a nested recommendation is not a viewer identity.
const webInitialObject = "ytInitial(?:Data|PlayerResponse)"

var (
	webCfgStart  = regexp.MustCompile(`^(?:window\s*\.\s*)?ytcfg\s*\.\s*set\s*\(\s*\{`)
	webDataStart = regexp.MustCompile(`^(?:(?:(?:var|let|const)\s+|window\s*\.\s*)?` + webInitialObject +
		`|window\s*\[\s*(?:"` + webInitialObject + `"|'` + webInitialObject + `')\s*\])\s*=\s*\{`)
)

func (s *webStatus) readWebScript(src []byte) {
	if !bytes.Contains(src, []byte("ytcfg")) && !bytes.Contains(src, []byte("ytInitial")) {
		return
	}
	// Scan once, keeping quoted strings, comments and nested JS out of
	// statement boundaries. Skip ambiguous JavaScript rather than guessing.
	start, depth := 0, 0
	for i := 0; i < len(src); i++ {
		switch src[i] {
		case '<':
			if bytes.HasPrefix(src[i:], []byte("<!--")) {
				return // legacy script comment
			}
		case '"', '\'', '`':
			quote := src[i]
			for i++; i < len(src) && src[i] != quote; i++ {
				if src[i] == '\\' {
					i++
				} else if quote == '`' && bytes.HasPrefix(src[i:], []byte("${")) {
					return // nested expressions require a full JavaScript parser
				}
			}
			if i >= len(src) {
				return
			}
		case '/':
			leading := len(bytes.TrimSpace(src[start:i])) == 0
			switch {
			case bytes.HasPrefix(src[i:], []byte("//")):
				end := bytes.IndexAny(src[i:], "\r\n")
				if end < 0 {
					return
				}
				i += end
			case bytes.HasPrefix(src[i:], []byte("/*")):
				end := bytes.Index(src[i+2:], []byte("*/"))
				if end < 0 {
					return
				}
				i += end + 3
			default:
				return // may begin a regular expression
			}
			if leading {
				start = i + 1
			}
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
			if depth < 0 {
				return
			}
		case '\n', '\r':
			// Two complete assignments may be separated by a newline
			// instead of an explicit semicolon.
			if depth == 0 && i > start && (src[i-1] == ')' || src[i-1] == '}') {
				prev := bytes.TrimSpace(src[start:i])
				next := bytes.TrimLeft(src[i+1:], " \t\r\n")
				if (webCfgStart.Match(prev) || webDataStart.Match(prev)) && (webCfgStart.Match(next) || webDataStart.Match(next)) {
					s.readWebStatement(prev)
					start = i + 1
				}
			}
		case ';':
			if depth == 0 {
				s.readWebStatement(bytes.TrimSpace(src[start:i]))
				start = i + 1
			}
		}
	}
	if depth == 0 {
		s.readWebStatement(bytes.TrimSpace(src[start:]))
	}
}

func (s *webStatus) readWebStatement(stmt []byte) {
	// Project just the identity fields, even when the page contains a very
	// large list of videos or a complete player response.
	if start := webCfgStart.FindIndex(stmt); start != nil && stmt[len(stmt)-1] == ')' {
		var cfg struct {
			Login   webFlag         `json:"LOGGED_IN"`
			Premium webFlag         `json:"IS_PREMIUM_SUBSCRIBER"`
			Channel webChannelField `json:"CHANNEL_ID"`
		}
		cfg.Channel = webChannelField{s.channel, s.channelConflict}
		if json.Unmarshal(stmt[start[1]-1:len(stmt)-1], &cfg) != nil {
			return
		}
		s.channel, s.channelConflict = cfg.Channel.id, cfg.Channel.conflict
		s.recordWebFlags(cfg.Login, cfg.Premium)
		return
	}
	start := webDataStart.FindIndex(stmt)
	if start == nil || !bytes.Contains(stmt, []byte("mainAppWebResponseContext")) {
		return
	}
	var doc struct {
		Response struct {
			Main struct {
				LoggedOut webFlag `json:"loggedOut"`
				Premium   webFlag `json:"isPremiumSubscriber"`
			} `json:"mainAppWebResponseContext"`
		} `json:"responseContext"`
	}
	if json.Unmarshal(stmt[start[1]-1:], &doc) == nil {
		main := doc.Response.Main
		s.recordWebFlags(webFlag{main.LoggedOut.no, main.LoggedOut.yes}, main.Premium)
	}
}

func (s *webStatus) recordWebFlags(login, premium webFlag) {
	s.loggedIn = s.loggedIn || login.yes
	s.loggedOut = s.loggedOut || login.no
	s.premium = s.premium || premium.yes
	s.nonPremium = s.nonPremium || premium.no
}

// Preserve conflicting values even across duplicate JSON keys. An unexpected
// field type must not discard a valid logout signal in the same object.
type webFlag struct{ yes, no bool }

func (f *webFlag) UnmarshalJSON(raw []byte) error {
	switch string(raw) {
	case "true":
		f.yes = true
	case "false":
		f.no = true
	}
	return nil
}

type webChannelField struct {
	id       string
	conflict bool
}

func (f *webChannelField) UnmarshalJSON(raw []byte) error {
	var id string
	if f.conflict || json.Unmarshal(raw, &id) != nil || !strings.HasPrefix(id, "UC") {
		return nil
	}
	if f.id != "" && f.id != id {
		f.id, f.conflict = "", true
	} else {
		f.id = id
	}
	return nil
}
