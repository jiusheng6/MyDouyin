package plugin

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"
)

// signCert makes a certificate of cn signed by parent, or by itself.
func signCert(t *testing.T, cn string, ca bool, ip string, aia string, parent *tls.Certificate) *tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: cn},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: ca, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature,
	}
	if ca {
		tmpl.KeyUsage |= x509.KeyUsageCertSign
	} else {
		tmpl.IPAddresses = []net.IP{net.ParseIP(ip)}
		tmpl.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
		tmpl.IssuingCertificateURL = []string{aia}
	}
	signer, signKey := tmpl, any(key)
	if parent != nil {
		signer, signKey = parent.Leaf, parent.PrivateKey
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, signer, &key.PublicKey, signKey)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}
}

// #1772: a server that leaves out its intermediate certificate works, while one
// with a wrong name or an unknown root still does not.
func TestPluginCompletesCertificateChain1772(t *testing.T) {
	const aia = "http://ca.example/inter.crt"
	root := signCert(t, "root", true, "", "", nil)
	inter := signCert(t, "inter", true, "", "", root)
	stranger := signCert(t, "stranger", true, "", "", nil)
	for _, tc := range []struct {
		name, ip string
		signer   *tls.Certificate
		ok       bool
	}{
		{"missing intermediate", "127.0.0.1", inter, true},
		{"wrong name", "127.0.0.9", inter, false},
		{"unknown root", "127.0.0.1", stranger, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
			srv.TLS = &tls.Config{Certificates: []tls.Certificate{*signCert(t, "leaf", false, tc.ip, aia, tc.signer)}}
			srv.StartTLS()
			defer srv.Close()
			// Stands in for the internet: the CA's site is asked through it.
			proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.String() != aia {
					t.Errorf("proxy got %s", r.URL)
				}
				w.Write(tc.signer.Certificate[0])
			}))
			defer proxy.Close()

			h, err := newPluginNetHost(Manifest{ID: "nas", Network: NetworkPolicy{ProxyPolicy: "system", AllowConfiguredOrigins: true}}, RuntimeConfig{ProxyURL: proxy.URL}, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer h.close()
			h.roots = x509.NewCertPool()
			h.roots.AddCert(root.Leaf)
			h.lookupNetIP = func(context.Context, string, string) ([]netip.Addr, error) {
				return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
			}
			if err := h.origins.setPending([]string{srv.URL}); err != nil {
				t.Fatal(err)
			}
			resp, err := h.client.PostForm(srv.URL, url.Values{"a": {"b"}})
			if (err == nil) != tc.ok {
				t.Fatalf("err = %v, want ok = %v", err, tc.ok)
			}
			if err == nil {
				resp.Body.Close()
			}
		})
	}
}

func TestMediaServerTellsWhyItCannotConnect1772(t *testing.T) {
	reg, err := NewRegistry(RegistryOptions{PluginsDir: t.TempDir(), ProfileDir: t.TempDir(), DisableBuiltin: true})
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv.Close()
	for _, id := range []string{"jellyfin", "emby"} {
		bundle, _ := BuiltinBundle(id)
		if _, err := reg.Install(bundle); err != nil {
			t.Fatal(err)
		}
		inst, err := reg.Open(id)
		if err != nil {
			t.Fatal(err)
		}
		_, err = inst.(Configurable).CallAction(context.Background(), "test_and_save", map[string]string{
			"server_url": srv.URL, "auth_mode": "password", "username": "alice", "password": "x",
		})
		if err == nil || !strings.Contains(err.Error(), "certificate") {
			t.Errorf("%s: err = %v, want the certificate named", id, err)
		}
	}
}
