package gateway

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net/http"
	"testing"
	"time"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

func certificateFixture(t *testing.T) contract.AuthSecret {
	t.Helper()
	key, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	ca := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Test CA"},
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
	}
	caDER, e := x509.CreateCertificate(rand.Reader, ca, ca, &key.PublicKey, key)
	if e != nil {
		t.Fatal(e)
	}
	parsed, e := x509.ParseCertificate(caDER)
	if e != nil {
		t.Fatal(e)
	}
	leaf := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "Test client"},
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	leafDER, e := x509.CreateCertificate(rand.Reader, leaf, parsed, &key.PublicKey, key)
	if e != nil {
		t.Fatal(e)
	}
	priv, e := x509.MarshalPKCS8PrivateKey(key)
	if e != nil {
		t.Fatal(e)
	}
	return contract.AuthSecret{
		CertificatePEM: string(pem.EncodeToMemory(&pem.Block{
			Type: "CERTIFICATE", Bytes: leafDER,
		})),
		PrivateKeyPEM: string(pem.EncodeToMemory(&pem.Block{
			Type: "PRIVATE KEY", Bytes: priv,
		})),
		CAPEM: string(pem.EncodeToMemory(&pem.Block{
			Type: "CERTIFICATE", Bytes: caDER,
		})),
	}
}

func TestCertificateTransportPoolsUseExactVersionAndStayBounded(t *testing.T) {
	secret := certificateFixture(t)
	u := &upstream{pools: newOutboundPools(&http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}}, 100)}
	first, e := u.poolsForCertificate("one", secret)
	if e != nil {
		t.Fatal(e)
	}
	again, e := u.poolsForCertificate("one", secret)
	if e != nil || again != first {
		t.Fatal("same immutable version lost connection pool")
	}
	second, e := u.poolsForCertificate("two", secret)
	if e != nil || second == first {
		t.Fatal("rotation reused old certificate pool")
	}
	third, e := u.poolsForCertificate("three", secret)
	if e != nil || third == first || third == second || len(u.tlsPools) != 2 {
		t.Fatal("certificate pools unbounded or version confused")
	}
	transport := third.short.Transport.(*http.Transport)
	if transport.TLSClientConfig.InsecureSkipVerify || transport.TLSClientConfig.RootCAs == nil || len(transport.TLSClientConfig.Certificates) != 1 {
		t.Fatal("mTLS disabled server validation or missed identity")
	}
	streamTLS := third.continuous.Transport.(*http.Transport)
	if streamTLS == transport || streamTLS.MaxConnsPerHost != 100 || len(streamTLS.TLSClientConfig.Certificates) != 1 || streamTLS.TLSClientConfig.RootCAs == nil || streamTLS.TLSClientConfig.InsecureSkipVerify {
		t.Fatal("incorrect continuous mTLS pool")
	}
	u.closeIdle()
	if len(u.tlsPools) != 0 {
		t.Fatal("retired snapshot retained certificate transports")
	}
}
