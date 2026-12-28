package davsync

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"douyin/internal/companion"
	"douyin/internal/dy"
)

// loginDevice is the device file a session was signed in on, which goes where
// the session does.
var loginDevice = map[string]string{
	"Douyin/bilibili-session.json": "Douyin/bilibili-device.json",
	"Douyin/hongguo-session.json":  "Douyin/hongguo-device.json",
}

// LoginSet is the logins, a row for each account file. files is what this
// device has, by IsAccountPath; put signs it in as the files say. Signing out
// here signs no other device out.
func LoginSet(files func(ctx context.Context) ([]File, error), put func(ctx context.Context, files []File) error) Set {
	return Set{
		Name: "accounts",
		Keep: true,
		Read: func(ctx context.Context) (map[string]Local, func([]string) []string, error) {
			have, err := files(ctx)
			if err != nil {
				return nil, nil, err
			}
			rows := map[string]Local{}
			for _, f := range have {
				login := readLogin(f.Data)
				if !signedIn(f) || login.over(time.Now()) {
					continue
				}
				row := []File{f}
				if i := slices.IndexFunc(have, func(d File) bool { return d.Path == loginDevice[f.Path] }); i >= 0 {
					row = append(row, have[i])
				}
				v, err := json.Marshal(row)
				if err != nil {
					return nil, nil, err
				}
				rows[f.Path] = Local{V: v, T: login.at}
			}
			return rows, nil, nil
		},
		Join: IsAccountList,
		Adds: func(mine, in json.RawMessage) bool {
			has := readLogin(loginFile(in)).ids
			return slices.ContainsFunc(readLogin(loginFile(mine)).ids, func(id string) bool { return !slices.Contains(has, id) })
		},
		Hash: func(_ string, v json.RawMessage) string {
			b := loginFile(v)
			if b == nil {
				return ""
			}
			return readLogin(b).hash(b)
		},
		Takes: IsAccountPath,
		Apply: func(ctx context.Context, rows map[string]json.RawMessage) error {
			var in []File
			for _, v := range rows {
				var row []File
				if len(v) > 0 && json.Unmarshal(v, &row) == nil {
					in = append(in, accountFiles(row)...)
				}
			}
			slices.SortFunc(in, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
			return put(ctx, in)
		},
	}
}

// loginFile is the account file of a row, without its device file.
func loginFile(v json.RawMessage) []byte {
	var row []File
	if len(v) == 0 || json.Unmarshal(v, &row) != nil || len(row) == 0 {
		return nil
	}
	return row[0].Data
}

// signedIn is whether an account file holds a login to sync: not a visitor's
// cookies, nor a device file, which its session brings along.
func signedIn(f File) bool {
	switch {
	case !IsAccountPath(f.Path) || strings.HasSuffix(f.Path, "-device.json"):
		return false
	case f.Path == "Douyin/cookies.json" || f.Path == "TikTok/cookies.json":
		var cs []dy.Cookie
		return json.Unmarshal(f.Data, &cs) == nil && dy.LoggedIn(cs)
	}
	if id, ok := companion.PluginSessionIDFromPath(f.Path); ok {
		return companion.InspectPluginSession(id, f.Data).LoggedIn
	}
	return len(f.Data) > 0
}

// sessionNames are the cookies and fields that stay the same from one login to
// the next; the others around them change as the app is used.
var sessionNames = map[string]bool{
	"sessionid": true, "sessdata": true, "auth_token": true, "web_session": true, "z_c0": true,
	"wr_rt": true, "reddit_session": true, "ai_movie_session": true, "refreshtoken": true,
}

// login is what an account file tells of the logins in it.
type login struct {
	ids   []string
	at    int64 // when the latest was made, 0 unknown
	until int64 // when the last of them ends, 0 unknown
}

func (l login) over(now time.Time) bool { return l.until != 0 && l.until < now.UnixMilli() }

// hash tells one login from another, whatever else in the file changes.
func (l login) hash(b []byte) string {
	if len(l.ids) == 0 {
		return hashJSON(b, []string{"updated_at", "verified_at"})
	}
	ids := slices.Compact(slices.Sorted(slices.Values(l.ids)))
	sum := sha256.Sum256([]byte(strings.Join(ids, "\n")))
	return hex.EncodeToString(sum[:8])
}

func readLogin(b []byte) login {
	var l login
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var x any
	if dec.Decode(&x) == nil {
		l.walk(x)
	}
	return l
}

func (l *login) walk(x any) {
	switch x := x.(type) {
	case []any:
		for _, v := range x {
			l.walk(v)
		}
	case map[string]any:
		if name, ok := x["name"].(string); ok {
			if value, ok := x["value"].(string); ok { // a cookie
				var end int64
				for _, k := range []string{"expires", "expirationDate"} {
					switch v := x[k].(type) {
					case json.Number:
						secs, _ := v.Float64()
						end = max(end, int64(secs))
					case string:
						if t, err := time.Parse(time.RFC3339, v); err == nil {
							end = max(end, t.Unix())
						}
					}
				}
				l.field(name, value, end)
				return
			}
		}
		for k, v := range x {
			switch v := v.(type) {
			case string:
				if k == "cookie" {
					for pair := range strings.SplitSeq(v, ";") {
						name, value, _ := strings.Cut(strings.TrimSpace(pair), "=")
						l.field(name, value, 0)
					}
				}
				l.field(k, v, 0)
			case json.Number:
				if k == "saved_at" {
					n, _ := v.Int64()
					l.made(n, 0)
				}
			case bool:
				if k == "expired" && v {
					l.until = 1
				}
			default:
				l.walk(v)
			}
		}
	}
}

// field takes one cookie, exp its end in Unix seconds or 0.
func (l *login) field(name, value string, exp int64) {
	name = strings.ToLower(name)
	if value == "" {
		return
	}
	if name == "sid_guard" {
		l.made(dy.SidGuard(value))
		return
	}
	if !sessionNames[name] {
		return
	}
	l.ids = append(l.ids, value)
	if name == "sessdata" { // <id>,<end>,<check>
		value, _ = url.QueryUnescape(value)
		if p := strings.Split(value, ","); len(p) >= 2 {
			if end, _ := strconv.ParseInt(p[1], 10, 64); end > 0 {
				l.made(end-180*24*3600, end)
			}
		}
		return
	}
	if name != "sessionid" && exp > 0 {
		// How long the site had it last is not told, but the later of two
		// logins ends later. 400 days is the longest a browser keeps one.
		l.made(exp-400*24*3600, exp)
	}
}

func (l *login) made(at, until int64) {
	if at <= 0 {
		return
	}
	if at < 1e11 { // seconds
		at *= 1000
	}
	l.at, l.until = max(l.at, at), max(l.until, until*1000)
}
