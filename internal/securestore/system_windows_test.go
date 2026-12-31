package securestore

import (
	"bytes"
	"testing"
)

func TestDPAPIRoundTripAndTamper(t *testing.T) {
	p := system()
	plain := []byte(`[{"name":"sessionid","value":"win_dpapi_secret"}]`)
	sealed, err := p.Protect(plain)
	if err != nil {
		t.Fatalf("Protect: %v", err)
	}
	if bytes.Contains(sealed, []byte("win_dpapi_secret")) {
		t.Fatal("DPAPI output contains the plaintext")
	}
	if got, err := p.Unprotect(sealed); err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("Unprotect = %q, %v; want %q", got, err, plain)
	}
	if _, err := DPAPI("another app").Unprotect(sealed); err == nil {
		t.Fatal("opened without the app's entropy")
	}
	sealed[len(sealed)-1] ^= 0xff
	if _, err := p.Unprotect(sealed); err == nil {
		t.Fatal("opened a tampered blob")
	}
}
