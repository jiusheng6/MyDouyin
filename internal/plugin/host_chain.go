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

// chainTransport is the transport for a host that sent its certificate without
// the intermediate ones, as a home server behind a misconfigured reverse proxy
// does, or nil when that is not what err is. Windows and macOS get those from
// the address in the certificate by themselves; Go on Android and Linux does
// not, so a server fine on the desktop failed on the phone (#1772).
func (h *pluginNetHost) chainTransport(ctx context.Context, u *url.URL, err error) *http.Transport {
	var failed *tls.CertificateVerificationError
	if !errors.As(err, &failed) {
		return nil
	}
	var fetched []*x509.Certificate
	verify := func(certs []*x509.Certificate) error {
		opts := x509.VerifyOptions{DNSName: u.Hostname(), Roots: h.roots, Intermediates: x509.NewCertPool()}
		for _, c := range slices.Concat(certs[1:], fetched) {
			opts.Intermediates.AddCert(c)
		}
		_, err := certs[0].Verify(opts)
		return err
	}
	for range 4 {
		err := verify(failed.UnverifiedCertificates)
		if err == nil {
			tr := h.newTransport(false)
			tr.TLSClientConfig = &tls.Config{
				InsecureSkipVerify: true, // VerifyConnection does all of the checking
				VerifyConnection:   func(cs tls.ConnectionState) error { return verify(cs.PeerCertificates) },
			}
			return tr
		}
		var unknown x509.UnknownAuthorityError
		if !errors.As(err, &unknown) {
			return nil
		}
		issuer, err := h.fetchIssuer(ctx, unknown.Cert)
		if err != nil {
			return nil
		}
		fetched = append(fetched, issuer)
	}
	return nil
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
