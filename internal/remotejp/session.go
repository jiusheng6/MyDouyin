package remotejp

import (
	"net/url"
	"time"

	"github.com/egoist/mygo"
)

// SessionSource reads just the host-only Web gateway login in the matching
// application session. It never asks the browser for platform credentials.
func SessionSource(origin string, session *mygo.Session) func() (string, error) {
	return func() (string, error) {
		u, err := url.Parse(origin)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || session == nil {
			return "", ErrLogin
		}
		host := u.Hostname()
		g, err := session.Cookies.List(mygo.CookieFilter{URL: origin + "/session", Name: "mydouyin_web", Domain: host, Path: "/"})
		if err != nil || len(g) != 1 || g[0].Domain != host || !g[0].Secure || !g[0].HTTPOnly || !g[0].Expires.After(time.Now()) {
			return "", ErrLogin
		}
		return g[0].Value, nil
	}
}
