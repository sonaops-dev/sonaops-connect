package contract

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net/url"
	"strings"
	"time"
)

type AuthSecret struct {
	Username       string `json:"username,omitempty"`
	Password       string `json:"password,omitempty"`
	Token          string `json:"token,omitempty"`
	Value          string `json:"value,omitempty"`
	ClientID       string `json:"client_id,omitempty"`
	ClientSecret   string `json:"client_secret,omitempty"`
	CertificatePEM string `json:"certificate_pem,omitempty"`
	PrivateKeyPEM  string `json:"private_key_pem,omitempty"`
	CAPEM          string `json:"ca_pem,omitempty"`
}

func (s AuthSecret) Validate(kind string) error {
	required := []string{}
	copy := s
	switch kind {
	case "basic":
		required = []string{s.Username, s.Password}
		copy.Username = ""
		copy.Password = ""
		if strings.Contains(s.Username, ":") {
			return errors.New("basic username cannot contain colon")
		}
	case "bearer":
		if !ValidBearerToken(s.Token) {
			return errors.New("invalid Bearer token")
		}
		required = []string{s.Token}
		copy.Token = ""
	case "api_key":
		required = []string{s.Value}
		copy.Value = ""
	case "oauth2_client_credentials":
		required = []string{s.ClientID, s.ClientSecret}
		copy.ClientID = ""
		copy.ClientSecret = ""
	case "client_certificate":
		if _, err := s.Certificate(); err != nil {
			return err
		}
		copy.CertificatePEM = ""
		copy.PrivateKeyPEM = ""
		copy.CAPEM = ""
	default:
		return errors.New("invalid credential kind")
	}
	if copy != (AuthSecret{}) {
		return errors.New("credential fields do not match profile kind")
	}
	for _, v := range required {
		if v == "" || len(v) > 8192 || strings.IndexFunc(v, func(r rune) bool { return r < 32 || r == 127 }) >= 0 {
			return errors.New("invalid credential value")
		}
	}
	return nil
}

func (s AuthSecret) Certificate() (tls.Certificate, error) {
	cert, err := tls.X509KeyPair([]byte(s.CertificatePEM), []byte(s.PrivateKeyPEM))
	if err != nil || len(cert.Certificate) == 0 {
		return cert, errors.New("invalid certificate or private key")
	}
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil || time.Now().Before(leaf.NotBefore) || !time.Now().Before(leaf.NotAfter) {
		return cert, errors.New("client certificate is not currently valid")
	}
	if leaf.IsCA || (leaf.KeyUsage != 0 && leaf.KeyUsage&x509.KeyUsageDigitalSignature == 0) {
		return cert, errors.New("certificate must be a client leaf capable of signing")
	}
	usage := len(leaf.ExtKeyUsage) == 0
	for _, u := range leaf.ExtKeyUsage {
		if u == x509.ExtKeyUsageAny || u == x509.ExtKeyUsageClientAuth {
			usage = true
		}
	}
	if !usage {
		return cert, errors.New("certificate does not allow client authentication")
	}
	cert.Leaf = leaf
	if s.CAPEM != "" {
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM([]byte(s.CAPEM)) {
			return cert, errors.New("invalid CA certificate")
		}
		rest := []byte(s.CAPEM)
		for len(rest) > 0 {
			b, r := pem.Decode(rest)
			if b == nil {
				return cert, errors.New("invalid CA PEM")
			}
			if b.Type != "CERTIFICATE" {
				return cert, errors.New("CA PEM must only contain certificates")
			}
			rest = r
		}
	}
	return cert, nil
}

func (s AuthSecret) OAuthBasic() string {
	return url.QueryEscape(s.ClientID) + ":" + url.QueryEscape(s.ClientSecret)
}

func ValidBearerToken(value string) bool {
	if value == "" || len(value) > 8192 {
		return false
	}
	padding := false
	for _, b := range []byte(value) {
		if b == '=' {
			padding = true
			continue
		}
		if padding || !((b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || strings.ContainsRune("-._~+/", rune(b))) {
			return false
		}
	}
	return value[0] != '='
}
