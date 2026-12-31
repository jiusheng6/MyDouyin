package companion

import (
	"bytes"
	"encoding/json"
	"math"
	"net/url"
	"path"
	"strings"
	"time"

	"douyin/internal/plugin"
)

var coreNonPluginSessionFiles = map[string]bool{
	"bilibili-session.json": true,
	"youtube-session.json":  true,
	"renren-session.json":   true,
	"hongguo-session.json":  true,
	"ximalaya-session.json": true,
}

func pluginTopLevelFile(rel string) (string, bool) {
	clean := path.Clean(rel)
	if clean != rel || !strings.HasPrefix(clean, "Douyin/") {
		return "", false
	}
	base := strings.TrimPrefix(clean, "Douyin/")
	if base == "" || strings.Contains(base, "/") {
		return "", false
	}
	return base, true
}

// PluginSessionIDFromPath reports whether rel is a plugin session file
// ("Douyin/<id>-session.json", excluding core non-plugin platform sessions)
// and returns the plugin ID.
func PluginSessionIDFromPath(rel string) (string, bool) {
	base, ok := pluginTopLevelFile(rel)
	if !ok || coreNonPluginSessionFiles[base] || !strings.HasSuffix(base, "-session.json") {
		return "", false
	}
	id := strings.TrimSuffix(base, "-session.json")
	if id == "" {
		return "", false
	}
	return id, true
}

// PluginSecretsIDFromPath reports whether rel is a plugin secrets file
// ("Douyin/<id>-secrets.json") and returns the plugin ID.
func PluginSecretsIDFromPath(rel string) (string, bool) {
	base, ok := pluginTopLevelFile(rel)
	if !ok || !strings.HasSuffix(base, "-secrets.json") {
		return "", false
	}
	id := strings.TrimSuffix(base, "-secrets.json")
	if id == "" {
		return "", false
	}
	return id, true
}

// IsPluginAuthOrStatePath reports whether rel is a plugin-owned session,
// secret, origin, kv, or history file directly under Douyin/. Companion sync
// must not delete these files when switching to a companion that lacks data
// for that plugin.
func IsPluginAuthOrStatePath(rel string) bool {
	if _, ok := PluginSessionIDFromPath(rel); ok {
		return true
	}
	if _, ok := PluginSecretsIDFromPath(rel); ok {
		return true
	}
	base, ok := pluginTopLevelFile(rel)
	if !ok {
		return false
	}
	for _, suffix := range []string{"-origins.json", "-kv.json", "-history.json"} {
		if strings.HasSuffix(base, suffix) && len(base) > len(suffix) {
			return true
		}
	}
	return false
}

// HasPluginSecrets reports whether raw is a JSON object containing at least
// one non-empty secret value.
func HasPluginSecrets(raw []byte) bool {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return false
	}
	var m map[string]string
	if json.Unmarshal(trimmed, &m) != nil {
		return false
	}
	for k, v := range m {
		if strings.TrimSpace(k) != "" && strings.TrimSpace(v) != "" {
			return true
		}
	}
	return false
}

// PluginSessionInfo summarizes whether a persisted plugin session file holds a
// real authenticated login (as opposed to empty or guest-only cookies).
type PluginSessionInfo struct {
	LoggedIn bool
	Username string
}

type rawPersistedPluginCookie struct {
	Name           string          `json:"name"`
	Value          string          `json:"value"`
	Expires        json.RawMessage `json:"expires"`
	ExpirationDate json.RawMessage `json:"expirationDate"`
}

func cookieNotExpired(c rawPersistedPluginCookie, now time.Time) bool {
	for _, raw := range []json.RawMessage{c.Expires, c.ExpirationDate} {
		t, ok := parseFlexibleExpiry(raw)
		if ok {
			return now.Before(t)
		}
	}
	return true
}

func parseFlexibleExpiry(raw json.RawMessage) (time.Time, bool) {
	s := bytes.TrimSpace(raw)
	if len(s) == 0 || bytes.Equal(s, []byte("null")) {
		return time.Time{}, false
	}
	if s[0] == '"' {
		var str string
		if json.Unmarshal(s, &str) != nil {
			return time.Time{}, false
		}
		str = strings.TrimSpace(str)
		if str == "" {
			return time.Time{}, false
		}
		if t, err := time.Parse(time.RFC3339Nano, str); err == nil {
			if t.IsZero() || t.Year() <= 1 {
				return time.Time{}, false
			}
			return t, true
		}
		if t, err := time.Parse(time.RFC3339, str); err == nil {
			if t.IsZero() || t.Year() <= 1 {
				return time.Time{}, false
			}
			return t, true
		}
		return time.Time{}, false
	}
	var num float64
	if json.Unmarshal(s, &num) == nil && !math.IsNaN(num) && !math.IsInf(num, 0) && num > 0 {
		return time.Unix(int64(math.Trunc(num)), 0), true
	}
	return time.Time{}, false
}

func addCookiePairsFromHeader(dst map[string]string, header string) {
	for _, part := range strings.Split(header, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.Trim(strings.TrimSpace(v), `"`)
		if k != "" && v != "" {
			dst[k] = v
		}
	}
}

func cookieLookup(cookies map[string]string, name string) string {
	if v := strings.TrimSpace(cookies[name]); v != "" {
		return v
	}
	for k, v := range cookies {
		if strings.EqualFold(k, name) && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

func decodeCookieDisplay(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if u, err := url.QueryUnescape(s); err == nil && strings.TrimSpace(u) != "" {
		s = strings.TrimSpace(u)
	}
	return s
}

// InspectPluginSessionOf is InspectPluginSession by the login cookies the
// plugin's manifest in reg declares, where it declares any. reg may be nil.
func InspectPluginSessionOf(reg *plugin.Registry, pluginID string, raw []byte) PluginSessionInfo {
	if reg != nil {
		if m, ok := reg.Manifest(pluginID); ok {
			return inspectPluginSession(m.EffectiveAuth(), raw)
		}
	}
	return InspectPluginSession(pluginID, raw)
}

// InspectPluginSession inspects a <pluginId>-session.json payload and reports
// whether it contains a valid authenticated session for pluginID. An official
// plugin's is judged by the manifest the app ships, installed or not.
func InspectPluginSession(pluginID string, raw []byte) PluginSessionInfo {
	return inspectPluginSession(plugin.Manifest{ID: pluginID}.EffectiveAuth(), raw)
}

func inspectPluginSession(auth *plugin.AuthSpec, raw []byte) PluginSessionInfo {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("{}")) || bytes.Equal(trimmed, []byte("[]")) || bytes.Equal(trimmed, []byte("null")) {
		return PluginSessionInfo{}
	}

	now := time.Now()
	cookies := map[string]string{}
	var (
		legacyCookie    string
		anonymousID     string
		isAuthenticated *bool
		userID          string
		nickname        string
		hasAnyJSONKey   bool
	)

	switch trimmed[0] {
	case '{':
		var sess struct {
			Cookie          string                     `json:"cookie"`
			AnonymousID     string                     `json:"anonymous_id"`
			IsAuthenticated *bool                      `json:"is_authenticated"`
			UserID          string                     `json:"user_id"`
			Nickname        string                     `json:"nickname"`
			Cookies         []rawPersistedPluginCookie `json:"cookies"`
		}
		if json.Unmarshal(trimmed, &sess) != nil {
			return PluginSessionInfo{}
		}
		legacyCookie = strings.TrimSpace(sess.Cookie)
		anonymousID = strings.TrimSpace(sess.AnonymousID)
		isAuthenticated = sess.IsAuthenticated
		userID = strings.TrimSpace(sess.UserID)
		nickname = strings.TrimSpace(sess.Nickname)
		for _, ck := range sess.Cookies {
			name := strings.TrimSpace(ck.Name)
			val := strings.TrimSpace(ck.Value)
			if name == "" || val == "" || !cookieNotExpired(ck, now) {
				continue
			}
			cookies[name] = val
		}
		if legacyCookie != "" {
			if strings.Contains(legacyCookie, "=") {
				addCookiePairsFromHeader(cookies, legacyCookie)
			} else if auth != nil && len(auth.SessionCookies) == 1 && cookies[auth.SessionCookies[0]] == "" {
				// Session files from before the cookies list hold the bare
				// value of the plugin's one session cookie.
				cookies[auth.SessionCookies[0]] = legacyCookie
			}
		}
		var obj map[string]json.RawMessage
		if json.Unmarshal(trimmed, &obj) == nil {
			for k, v := range obj {
				switch k {
				case "cookie", "anonymous_id", "is_authenticated", "user_id", "nickname", "cookies":
					continue
				}
				vt := bytes.TrimSpace(v)
				if len(vt) > 0 && !bytes.Equal(vt, []byte("null")) && !bytes.Equal(vt, []byte(`""`)) && !bytes.Equal(vt, []byte("false")) && !bytes.Equal(vt, []byte("{}")) && !bytes.Equal(vt, []byte("[]")) {
					hasAnyJSONKey = true
				}
			}
		}
	case '[':
		var arr []rawPersistedPluginCookie
		if json.Unmarshal(trimmed, &arr) != nil {
			return PluginSessionInfo{}
		}
		for _, ck := range arr {
			name := strings.TrimSpace(ck.Name)
			val := strings.TrimSpace(ck.Value)
			if name == "" || val == "" || !cookieNotExpired(ck, now) {
				continue
			}
			cookies[name] = val
		}
	default:
		if strings.Contains(string(trimmed), "=") {
			addCookiePairsFromHeader(cookies, string(trimmed))
		}
	}

	explicitLoggedOut := isAuthenticated != nil && !*isAuthenticated

	present, declared := auth.SessionPresent(func(name string) bool { return cookieLookup(cookies, name) != "" })
	if declared {
		// A visitor's session cookie counts once the plugin knows whose it is.
		visitor := explicitLoggedOut || isAuthenticated == nil && anonymousID != ""
		if !present || auth.VisitorSession && visitor && userID == "" && nickname == "" {
			return PluginSessionInfo{}
		}
		twid := strings.TrimPrefix(decodeCookieDisplay(cookieLookup(cookies, "twid")), "u=")
		return PluginSessionInfo{
			LoggedIn: true,
			Username: firstNonEmptyStr(nickname, userID, twid, cookieLookup(cookies, "ds_user_id"),
				decodeCookieDisplay(cookieLookup(cookies, "wr_name")), cookieLookup(cookies, "wr_vid"),
				cookieLookup(cookies, "nickname"), cookieLookup(cookies, "uid"), "已导入 Cookie"),
		}
	}

	// Generic external or future CapCookieAuth plugins.
	authed := (isAuthenticated != nil && *isAuthenticated) ||
		(isAuthenticated == nil && anonymousID == "") ||
		userID != "" || nickname != ""
	if authed && (len(cookies) > 0 || legacyCookie != "" || hasAnyJSONKey) {
		return PluginSessionInfo{
			LoggedIn: true,
			Username: firstNonEmptyStr(nickname, userID, cookieLookup(cookies, "nickname"), cookieLookup(cookies, "uid"), "已导入 Cookie"),
		}
	}
	return PluginSessionInfo{}
}
