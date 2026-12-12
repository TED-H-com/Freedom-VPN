package control

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

func expiryTestCertificate(t *testing.T, serial int64, notAfter time.Time) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(serial), NotBefore: notAfter.Add(-48 * time.Hour), NotAfter: notAfter, IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

func TestAPI01_ControlCertificateExpiryUsesEarliestCertificate(t *testing.T) {
	base := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	leaf := expiryTestCertificate(t, 1, base.Add(90*24*time.Hour))
	intermediate := expiryTestCertificate(t, 2, base.Add(30*24*time.Hour))
	oldCA := expiryTestCertificate(t, 3, base.Add(10*24*time.Hour))
	newCA := expiryTestCertificate(t, 4, base.Add(400*24*time.Hour))
	var bundle []byte
	bundle = append(bundle, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: newCA})...)
	bundle = append(bundle, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("TEST ONLY not a key")})...)
	bundle = append(bundle, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("TEST ONLY not a certificate")})...)
	bundle = append(bundle, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: oldCA})...)

	registry := prometheus.NewRegistry()
	if _, _, err := registerCertificateExpiry(registry, tls.Certificate{Certificate: [][]byte{leaf, intermediate}}, bundle); err != nil {
		t.Fatal(err)
	}
	got := certificateExpiryValues(t, registry)
	want := map[string]float64{"server": float64(base.Add(30 * 24 * time.Hour).Unix()), "agent_ca": float64(base.Add(10 * 24 * time.Hour).Unix())}
	if len(got) != len(want) || got["server"] != want["server"] || got["agent_ca"] != want["agent_ca"] {
		t.Fatalf("expiry gauge = %v, want %v", got, want)
	}
	if _, _, err := registerCertificateExpiry(registry, tls.Certificate{Certificate: [][]byte{leaf}}, bundle); err == nil {
		t.Fatal("registering the gauge twice must fail rather than replace it")
	}
}

func TestAPI01_ControlCertificateExpiryRefusesEmptyInputs(t *testing.T) {
	leaf := expiryTestCertificate(t, 1, time.Now().Add(time.Hour))
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leaf})
	for name, tc := range map[string]struct {
		served tls.Certificate
		ca     []byte
		want   string
	}{
		"no served chain":    {served: tls.Certificate{}, ca: ca, want: "server TLS certificate expiry"},
		"unparsable chain":   {served: tls.Certificate{Certificate: [][]byte{[]byte("TEST ONLY")}}, ca: ca, want: "server TLS certificate expiry"},
		"no CA certificate":  {served: tls.Certificate{Certificate: [][]byte{leaf}}, ca: []byte("TEST ONLY"), want: "agent CA expiry"},
		"only unparsable CA": {served: tls.Certificate{Certificate: [][]byte{leaf}}, ca: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("TEST ONLY")}), want: "agent CA expiry"},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := registerCertificateExpiry(prometheus.NewRegistry(), tc.served, tc.ca)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want one naming %q", err, tc.want)
			}
		})
	}
}

// certificateExpiryValues gathers the expiry gauge as label value to sample.
func certificateExpiryValues(t *testing.T, registry *prometheus.Registry) map[string]float64 {
	t.Helper()
	families, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]float64{}
	for _, family := range families {
		if family.GetName() != certificateExpiryMetric {
			continue
		}
		if family.GetHelp() == "" {
			t.Fatal("expiry gauge has no help text")
		}
		for _, metric := range family.GetMetric() {
			labels := metric.GetLabel()
			if len(labels) != 1 || labels[0].GetName() != "certificate" {
				t.Fatalf("unexpected labels %v", labels)
			}
			values[labels[0].GetValue()] = metric.GetGauge().GetValue()
		}
	}
	return values
}
