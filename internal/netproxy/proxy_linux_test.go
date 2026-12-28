//go:build linux && !android

package netproxy

import (
	"net/http"
	"testing"
)

// GIO answers with the environment's proxy too, which must not lose NO_PROXY.
func TestLinuxSystemProxyKeepsNoProxy(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:7890")
	t.Setenv("NO_PROXY", "nas.example")
	for target, want := range map[string]string{
		"https://www.youtube.com/": "http://127.0.0.1:7890",
		"https://nas.example/":     "",
	} {
		req, err := http.NewRequest(http.MethodGet, target, nil)
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		if u, _ := new(Resolver).Proxy(req); u != nil {
			got = u.String()
		}
		if got != want {
			t.Errorf("%s goes through %q, want %q", target, got, want)
		}
	}
}
