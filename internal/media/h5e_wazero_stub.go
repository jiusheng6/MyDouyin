//go:build !((amd64 || arm64) && !ios)

package media

import (
	"errors"
	"net/http"
)

// WazeroH5E is absent here: wazero has no compiler for 32-bit CPUs and iOS
// lets no app make executable memory. Its interpreter needs about as long as
// a live segment plays, so the WebView stays the only decryptor.
type WazeroH5E struct{}

func NewWazeroH5E(string, string, *http.Client) *WazeroH5E { return nil }

func (*WazeroH5E) DecryptNALs([][]byte) ([][]byte, error) {
	return nil, errors.New("cctv h5e wazero: not on this platform")
}

func (*WazeroH5E) Close() error { return nil }
