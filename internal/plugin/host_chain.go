package plugin

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
)

// ChainIssuerFetcher fetches the certificate that signed c from c's AIA URL.
type ChainIssuerFetcher func(ctx context.Context, c *x509.Certificate) (*x509.Certificate, error)

// TLSChainCerts is the unverified chain a TLS handshake error carried, or nil
// when err is not a certificate verification failure.
func TLSChainCerts(err error) []*x509.Certificate {
	var failed *tls.CertificateVerificationError
	if !errors.As(err, &failed) {
		return nil
	}
	return failed.UnverifiedCertificates
}

// CompleteTLSChain completes certs by fetching missing issuers through fetch
// (at most four hops) and returns a VerifyConnection callback for them, or nil
// when the chain cannot be completed. Nothing vouches for the leaf yet, so
// fetch must only ask a public issuer address.
func CompleteTLSChain(ctx context.Context, roots *x509.CertPool, hostName string, certs []*x509.Certificate, fetch ChainIssuerFetcher) func([]*x509.Certificate) error {
	if len(certs) == 0 || fetch == nil {
		return nil
	}
	var fetched []*x509.Certificate
	verify := func(chain []*x509.Certificate) error {
		if len(chain) == 0 {
			return errors.New("plugin: no peer certificate")
		}
		opts := x509.VerifyOptions{DNSName: hostName, Roots: roots, Intermediates: x509.NewCertPool()}
		for _, c := range slices.Concat(chain[1:], fetched) {
			opts.Intermediates.AddCert(c)
		}
		_, err := chain[0].Verify(opts)
		return err
	}
	for range 4 {
		err := verify(certs)
		if err == nil {
			return verify
		}
		var unknown x509.UnknownAuthorityError
		if !errors.As(err, &unknown) {
			return nil
		}
		issuer, err := fetch(ctx, unknown.Cert)
		if err != nil {
			return nil
		}
		fetched = append(fetched, issuer)
	}
	return nil
}

// chainTransport is the transport for a host that sent its certificate without
// the intermediate ones, as a home server behind a misconfigured reverse proxy
// does, or nil when that is not what err is. Windows and macOS get those from
// the address in the certificate by themselves; Go on Android and Linux does
// not, so a server fine on the desktop failed on the phone (#1772).
func (h *pluginNetHost) chainTransport(ctx context.Context, u *url.URL, err error) *http.Transport {
	verify := CompleteTLSChain(ctx, h.roots, u.Hostname(), TLSChainCerts(err), h.fetchIssuer)
	if verify == nil {
		return nil
	}
	tr := h.newTransport(false)
	tr.TLSClientConfig = &tls.Config{
		InsecureSkipVerify: true, // VerifyConnection does all of the checking
		VerifyConnection:   func(cs tls.ConnectionState) error { return verify(cs.PeerCertificates) },
	}
	return tr
}

// fetchIssuer gets the certificate that signed c from the address c names.
// Nothing vouches for c yet, so only a public host is asked.
func (h *pluginNetHost) fetchIssuer(ctx context.Context, c *x509.Certificate) (*x509.Certificate, error) {
	i := slices.IndexFunc(c.IssuingCertificateURL, func(s string) bool {
		u, err := url.Parse(s)
		return err == nil && u.Scheme == "http"
	})
	if i < 0 {
		return nil, errors.New("plugin: certificate names no issuer address")
	}
	// By its own route: the server may be on the LAN, the CA is not.
	ctx = context.WithValue(ctx, routeKey{}, nil)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.IssuingCertificateURL[i], nil)
	if err != nil {
		return nil, err
	}
	if req, err = h.allowPublicMedia(req); err != nil {
		return nil, err
	}
	resp, err := h.roundTrip(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("plugin: issuer certificate: HTTP %d", resp.StatusCode)
	}
	der, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return nil, err
	}
	return x509.ParseCertificate(der)
}
