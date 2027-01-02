package core

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"

	"douyin/internal/plugin"
)

// imageChainRoots and imageChainIssuerFetcher are variables so tests can
// supply a private root and issuer instead of the system roots and the CA's
// public AIA address.
var (
	imageChainRoots         *x509.CertPool // nil means the system's
	imageChainIssuerFetcher = fetchImageIssuer
)

// imageChainTransport retries an image request with the missing intermediate
// certificates fetched through their AIA URLs, reusing the same completion as
// plugins' own requests (host_chain.go). A successful completion is kept per
// host, as the transport for that host.
type imageChainTransport struct {
	base  *http.Transport
	fixed sync.Map // host -> *http.Transport
}

func newImageChainTransport(base *http.Transport) *imageChainTransport {
	return &imageChainTransport{base: base}
}

func (t *imageChainTransport) CloseIdleConnections() {
	t.base.CloseIdleConnections()
	t.fixed.Range(func(_, v any) bool {
		v.(*http.Transport).CloseIdleConnections()
		return true
	})
}

func (t *imageChainTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	host := req.URL.Host
	if tr, ok := t.fixed.Load(host); ok {
		resp, err := tr.(*http.Transport).RoundTrip(req)
		if err == nil {
			return resp, nil
		}
		t.forget(req, host)
		return nil, err
	}
	resp, err := t.base.RoundTrip(req)
	if err == nil {
		return resp, nil
	}
	verify := plugin.CompleteTLSChain(req.Context(), imageChainRoots, req.URL.Hostname(), plugin.TLSChainCerts(err), imageChainIssuerFetcher)
	if verify == nil {
		return nil, err
	}
	retryReq := req.Clone(req.Context())
	if req.Body != nil && req.Body != http.NoBody {
		if req.GetBody == nil {
			return nil, err
		}
		body, berr := req.GetBody()
		if berr != nil {
			return nil, err
		}
		retryReq.Body = body
	}
	tr := t.base.Clone()
	tr.TLSClientConfig = &tls.Config{
		InsecureSkipVerify: true, // VerifyConnection does all of the checking
		VerifyConnection:   func(cs tls.ConnectionState) error { return verify(cs.PeerCertificates) },
	}
	t.fixed.Store(host, tr)
	resp, err = tr.RoundTrip(retryReq)
	if err != nil {
		t.forget(req, host)
		return nil, err
	}
	return resp, nil
}

// forget drops host's completed chain after a failure, as the server may have
// a new certificate. A cancelled request says nothing about that: covers
// scrolled past are cancelled all the time.
func (t *imageChainTransport) forget(req *http.Request, host string) {
	if req.Context().Err() == nil {
		t.fixed.Delete(host)
	}
}

// fetchImageIssuer reads the issuer certificate a leaf names in its AIA URL.
// Nothing vouches for the leaf yet, so only a public address is asked, over
// the image transports' own checked dialer.
func fetchImageIssuer(ctx context.Context, c *x509.Certificate) (*x509.Certificate, error) {
	var issuerURL *url.URL
	for _, raw := range c.IssuingCertificateURL {
		u, err := url.Parse(raw)
		if err == nil && u.Scheme == "http" {
			issuerURL = u
			break
		}
	}
	if issuerURL == nil {
		return nil, errors.New("image: certificate names no issuer address")
	}
	if err := checkImageURL(ctx, issuerURL, false); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, issuerURL.String(), nil)
	if err != nil {
		return nil, err
	}
	hc := &http.Client{Timeout: 10 * time.Second, Transport: directImageBase, CheckRedirect: checkImageRedirect}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("image: issuer certificate: " + resp.Status)
	}
	der, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return nil, err
	}
	return x509.ParseCertificate(der)
}
