// Command sign-bundle creates a detached signed synthetic suite for one API Bundle.
package main

import (
	"crypto/ed25519"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

func main() {
	key := flag.String("key", "", "local Ed25519 PKCS#8 PEM file")
	flag.Parse()
	if err := sign(*key, os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func sign(path string, in io.Reader, out io.Writer) error {
	raw, err := io.ReadAll(io.LimitReader(in, contract.MaxBundleBytes+1))
	var bundle contract.APIBundle
	if err != nil || len(raw) > contract.MaxBundleBytes || contract.DecodeDocument(raw, &bundle) != nil {
		return errors.New("invalid API Bundle")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return errors.New("cannot read signing key")
	}
	block, rest := pem.Decode(data)
	invalid := errors.New("expected one Ed25519 PKCS#8 private key")
	if block == nil || block.Type != "PRIVATE KEY" || len(rest) != 0 {
		return invalid
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	priv, ok := key.(ed25519.PrivateKey)
	if err != nil || !ok {
		return invalid
	}
	suite, err := contract.SignBundleCases(bundle, priv)
	if err != nil {
		return errors.New("bundle rejected by synthetic case signer")
	}
	return json.NewEncoder(out).Encode(suite)
}
