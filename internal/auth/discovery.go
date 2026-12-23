package auth

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
)

// DiscoveryTimeout is how long control waits for the identity provider's
// discovery document when it is given no HTTP client.
const DiscoveryTimeout = 10 * time.Second

// CheckIssuer reads issuer's discovery document the way NewBrowser does at
// start and returns nil when control could use it. Its error says in words why
// it could not: the document names another issuer, the provider answered with
// an HTTP error, the document is not the JSON control expects, the provider's
// TLS certificate did not verify, or the provider could not be reached. A nil
// client uses the client a start uses.
func CheckIssuer(ctx context.Context, issuer string, client *http.Client) error {
	if client == nil {
		client = &http.Client{Timeout: DiscoveryTimeout}
	}
	if _, err := oidc.NewProvider(oidc.ClientContext(ctx, client), issuer); err != nil {
		return discoveryReason(err, client.Timeout)
	}
	return nil
}

// httpStatus matches the status line go-oidc puts at the start of its error
// for an answer other than 200.
var httpStatus = regexp.MustCompile(`^([1-5][0-9][0-9] [A-Za-z' -]{0,40}): `)

// discoveryReason names why discovery failed. It keeps the status line of an
// HTTP error but not the body the provider sent with it.
func discoveryReason(err error, timeout time.Duration) error {
	var mismatch *oidc.IssuerMismatchError
	if errors.As(err, &mismatch) {
		for _, raw := range []string{mismatch.Discovered, mismatch.Provided} {
			u, err := url.Parse(raw)
			if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || len(raw) > 256 {
				return errors.New("the discovery document issuer must match oidc_issuer exactly, trailing slash included")
			}
		}
		return fmt.Errorf("the discovery document names the issuer %q, not oidc_issuer %q; they must match exactly, trailing slash included", mismatch.Discovered, mismatch.Provided)
	}
	var unknownCA x509.UnknownAuthorityError
	var wrongName x509.HostnameError
	var invalid x509.CertificateInvalidError
	switch {
	case errors.As(err, &unknownCA):
		return errors.New("the identity provider's TLS certificate is signed by an authority this host does not trust")
	case errors.As(err, &wrongName):
		return errors.New("the identity provider's TLS certificate does not name the issuer's host")
	case errors.As(err, &invalid):
		return errors.New("the identity provider's TLS certificate is expired or not valid for a server")
	}
	var lookup *net.DNSError
	if errors.As(err, &lookup) {
		return errors.New("the identity provider's host name did not resolve")
	}
	var netErr net.Error
	if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &netErr) && netErr.Timeout() {
		if timeout > 0 {
			return fmt.Errorf("the identity provider did not answer within %s", timeout)
		}
		return errors.New("the identity provider did not answer in time")
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return errors.New("nothing accepts connections at the identity provider's address")
	}
	if m := httpStatus.FindStringSubmatch(err.Error()); m != nil {
		return fmt.Errorf("the identity provider answered %s for its discovery document", strings.TrimSpace(m[1]))
	}
	if strings.Contains(err.Error(), "failed to decode provider discovery object") {
		return errors.New("the identity provider's discovery document is not the JSON control expects")
	}
	return errors.New("the identity provider's discovery document could not be read")
}
