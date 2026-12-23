package agent

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"syscall"

	"github.com/TED-H-com/Freedom-VPN/node/internal/controlclient"
	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
)

// EnrollFailure says in words why Enroll failed, for the operator who ran
// fvpn-agent enroll (§6.1, ENR02). A refusal from control is named by its
// stable error code and HTTP status, and a failure to reach control by its
// kind: name resolution, refused or unreachable address, TLS trust, the agent
// listener asking for a node certificate, or no answer in time. It never
// repeats the enrollment token or the request the agent sent. A failure on
// this machine, such as a state file that cannot be written, keeps the
// agent's own words.
func EnrollFailure(err error) string {
	if err == nil {
		return ""
	}
	var se *controlclient.StatusError
	if errors.As(err, &se) {
		return refusalReason(se)
	}
	if reason, ok := reachReason(err); ok {
		return reason
	}
	var transport *controlclient.EnrollTransportError
	if errors.Is(err, controlclient.ErrInvalidEnrollResponse) || errors.As(err, &transport) {
		return "control returned an invalid enrollment response"
	}
	return strings.TrimPrefix(err.Error(), "agent: ")
}

func refusalReason(se *controlclient.StatusError) string {
	switch apierr.Code(se.Code) {
	case apierr.EnrollmentTokenInvalid:
		return "control does not know this enrollment code; check that the token file holds the whole code exactly as the admin portal showed it"
	case apierr.EnrollmentTokenExpired:
		return "this enrollment code has expired; create a new one in the admin portal"
	case apierr.EnrollmentTokenRevoked:
		return "this enrollment code was revoked; create a new one in the admin portal"
	case apierr.EnrollmentKeyMismatch:
		return "this enrollment code was already used by another install; create a new one in the admin portal for this machine"
	case apierr.IdentityRevoked:
		return "the node this enrollment code installed has since been revoked or retired, so the code cannot be used again; create a new one in the admin portal"
	case apierr.NodeIncarnationActive:
		return "this node already has an active install; revoke the node in the admin portal before you reinstall it"
	case apierr.RateLimited:
		return "control is limiting requests (HTTP 429 RATE_LIMITED); wait a minute and run enroll again"
	case apierr.DependencyUnavailable:
		return "control cannot reach its database or another service it needs (HTTP 503 DEPENDENCY_UNAVAILABLE); run enroll again once control is healthy"
	}
	status := fmt.Sprintf("HTTP %d", se.Status)
	if apierr.Code(se.Code).Valid() {
		status += " " + se.Code
	}
	switch {
	case se.Status == 404 || se.Status == 405:
		return "control_url does not lead to control's enrollment route (" + status + "); enroll at control's public address, the installer's --enroll-url"
	case se.Status >= 500:
		return "control could not finish the enrollment (" + status + "); its log for this time says why"
	default:
		return "control refused the enrollment (" + status + ")"
	}
}

func reachReason(err error) (string, bool) {
	var op *net.OpError
	// Control's agent listener speaks only TLS 1.3 and requires a client
	// certificate, which a machine that has not enrolled does not have.
	if errors.As(err, &op) && op.Op == "remote error" && op.Err != nil && op.Err.Error() == "tls: certificate required" {
		return "control_url leads to control's agent listener, which asks for a node certificate this machine does not have yet; enroll at control's public address, the installer's --enroll-url", true
	}
	var unknown x509.UnknownAuthorityError
	if errors.As(err, &unknown) {
		return "control's TLS certificate is signed by an authority that server_ca_file does not name", true
	}
	var host x509.HostnameError
	if errors.As(err, &host) {
		return "control's TLS certificate does not name the host in control_url", true
	}
	var invalid x509.CertificateInvalidError
	if errors.As(err, &invalid) {
		return "control's TLS certificate is expired or not valid for a server", true
	}
	var verify *tls.CertificateVerificationError
	if errors.As(err, &verify) {
		return "control's TLS certificate could not be verified with server_ca_file", true
	}
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return "the host name in control_url did not resolve", true
	}
	var timeout interface{ Timeout() bool }
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded) || errors.As(err, &timeout) && timeout.Timeout() {
		return "control did not answer in time", true
	}
	switch {
	case errors.Is(err, syscall.ECONNREFUSED):
		return "nothing accepts connections at control_url's address", true
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		return "control_url's address cannot be reached from this machine", true
	}
	if errors.Is(err, http.ErrSchemeMismatch) {
		return "control_url's address answers without TLS; control_url must be control's HTTPS address", true
	}
	return "", false
}
