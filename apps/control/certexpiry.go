package control

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// certificateExpiryMetric tells monitoring when the certificates control serves
// and trusts stop being valid. The server value follows the pair control
// reloads from disk (certreload.go); the agent CA bundle is read at startup.
const certificateExpiryMetric = "fvpn_control_tls_certificate_not_after_seconds"

// earliestNotAfter returns the soonest NotAfter among DER certificates. Like
// x509.CertPool.AppendCertsFromPEM, it skips certificates that do not parse.
func earliestNotAfter(ders [][]byte) (time.Time, bool) {
	var earliest time.Time
	for _, der := range ders {
		certificate, err := x509.ParseCertificate(der)
		if err != nil {
			continue
		}
		if earliest.IsZero() || certificate.NotAfter.Before(earliest) {
			earliest = certificate.NotAfter
		}
	}
	return earliest, !earliest.IsZero()
}

// pemCertificates returns the DER bytes of every CERTIFICATE block in data.
func pemCertificates(data []byte) [][]byte {
	var ders [][]byte
	for {
		var block *pem.Block
		block, data = pem.Decode(data)
		if block == nil {
			return ders
		}
		if block.Type == "CERTIFICATE" {
			ders = append(ders, block.Bytes)
		}
	}
}

// registerCertificateExpiry exports the earliest expiry of the chain both
// listeners serve and of the agent client CA bundle. It returns the server
// series, which the reloader sets when it replaces the served pair.
func registerCertificateExpiry(registry *prometheus.Registry, served tls.Certificate, agentCA []byte) (prometheus.Gauge, error) {
	server, ok := earliestNotAfter(served.Certificate)
	if !ok {
		return nil, errors.New("cannot read server TLS certificate expiry")
	}
	agent, ok := earliestNotAfter(pemCertificates(agentCA))
	if !ok {
		return nil, errors.New("cannot read agent CA expiry")
	}
	gauge := prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: certificateExpiryMetric, Help: "Earliest NotAfter, in Unix seconds, of the certificates control uses: server is the chain both listeners serve now, which control rereads from disk every minute; agent_ca is the client CA bundle read at startup."}, []string{"certificate"})
	serverSeries := gauge.WithLabelValues("server")
	serverSeries.Set(float64(server.Unix()))
	gauge.WithLabelValues("agent_ca").Set(float64(agent.Unix()))
	if err := registry.Register(gauge); err != nil {
		return nil, err
	}
	return serverSeries, nil
}
