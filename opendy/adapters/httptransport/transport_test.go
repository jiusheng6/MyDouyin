package httptransport

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/margbug01/opendy/sdk"
)

func TestNoRedirectReturnsTheRedirect(t *testing.T) {
	followed := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/next" {
			followed++
			return
		}
		http.Redirect(w, r, "/next", http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	tr := NewWithClient(srv.Client())
	for _, tc := range []struct {
		noRedirect       bool
		status, followed int
	}{{true, 307, 0}, {false, 200, 1}} {
		resp, err := tr.Do(context.Background(), &sdk.Request{Method: "POST", URL: srv.URL, Body: []byte("x"), NoRedirect: tc.noRedirect})
		if err != nil || resp.StatusCode != tc.status || followed != tc.followed {
			t.Errorf("NoRedirect=%v: resp=%+v followed=%d err=%v", tc.noRedirect, resp, followed, err)
		}
	}
}
