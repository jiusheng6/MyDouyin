//go:build linux && !android

package netproxy

import (
	"net/url"

	mygonetproxy "github.com/egoist/mygo/netproxy"
	"golang.org/x/net/http/httpproxy"
)

// readSystemProxies asks GIO, which reads GNOME's and KDE's settings. GIO also
// answers with HTTP(S)_PROXY, but for example.com, not for the host NO_PROXY
// may exempt: with those set, Resolver.Proxy reads the environment itself.
func readSystemProxies() systemProxies {
	if env := httpproxy.FromEnvironment(); env.HTTPProxy != "" || env.HTTPSProxy != "" {
		return systemProxies{}
	}
	lookup := func(scheme string) *url.URL {
		return mygonetproxy.System(&url.URL{Scheme: scheme, Host: "example.com"})
	}
	return systemProxies{http: lookup("http"), https: lookup("https")}
}
