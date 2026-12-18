package releases

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// CheckStorage reaches one release storage origin the way the worker's
// downloads of release files do, and downloads nothing: it resolves the host,
// refuses a host that resolves to an address that is not public, completes
// the TLS handshake and sends one HEAD request for the origin's root. Any
// HTTP answer passes, because a storage origin need not serve its root; what
// the check shows is that the worker can reach the origin at all.
//
// A nil client dials the way NewHTTPSFetcher does. A failure is returned in
// words an operator can act on, without the server's own error text.
func CheckStorage(ctx context.Context, origin string, timeout time.Duration, client *http.Client) error {
	if timeout <= 0 {
		return errors.New("the check needs a positive fetch timeout")
	}
	u, e := url.Parse(origin)
	if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return errors.New("the origin is not an HTTPS origin")
	}
	if client == nil {
		client = &http.Client{Transport: storageTransport(timeout, net.DefaultResolver.LookupNetIP), Timeout: timeout}
	}
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, e := http.NewRequestWithContext(ctx, http.MethodHead, "https://"+strings.ToLower(u.Host)+"/", nil)
	if e != nil {
		return errors.New("the origin is not an HTTPS origin")
	}
	resp, e := c.Do(req)
	if e != nil {
		return storageWords(e, timeout)
	}
	resp.Body.Close()
	return nil
}

// storageWords says why a release storage origin could not be reached.
func storageWords(err error, timeout time.Duration) error {
	var nonpublic nonpublicError
	if errors.As(err, &nonpublic) {
		return fmt.Errorf("the storage host name resolves to %s, which is not a public address, and the worker downloads release files only from public addresses", nonpublic.addr.Unmap())
	}
	var lookup storageLookupError
	var dnsErr *net.DNSError
	if errors.As(err, &lookup) || errors.As(err, &dnsErr) {
		return errors.New("the storage host name did not resolve")
	}
	var unknownCA x509.UnknownAuthorityError
	var wrongName x509.HostnameError
	var invalid x509.CertificateInvalidError
	switch {
	case errors.As(err, &unknownCA):
		return errors.New("the storage's TLS certificate is signed by an authority this host does not trust")
	case errors.As(err, &wrongName):
		return errors.New("the storage's TLS certificate does not name the origin's host")
	case errors.As(err, &invalid):
		return errors.New("the storage's TLS certificate is expired or not valid for a server")
	}
	var netErr net.Error
	if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &netErr) && netErr.Timeout() {
		return fmt.Errorf("the storage did not answer within %s", timeout)
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return errors.New("nothing accepts connections at the storage's address")
	}
	return errors.New("the storage could not be reached")
}
