package contract

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"slices"
	"strings"
)

const MaxSignedCases = 256 << 10

// Synthetic assertions contain only contract names and fixed constants. No
// case library, user payload, execution result or environment input is read.
type SyntheticAssertion struct {
	APIKey   string `json:"api_key"`
	Scenario string `json:"scenario"`
	Field    string `json:"field"`
	Message  string `json:"message"`
}

type SyntheticSuite struct {
	Kind         string               `json:"kind"`
	BundleDigest string               `json:"bundle_digest"`
	Signer       string               `json:"signer"`
	Cases        []SyntheticAssertion `json:"cases"`
}
type SignedSuite struct {
	Suite     SyntheticSuite `json:"suite"`
	Signature string         `json:"signature"`
}

func syntheticSuite(b APIBundle, pub ed25519.PublicKey) (SyntheticSuite, error) {
	digest, err := b.ContentDigest()
	if err != nil {
		return SyntheticSuite{}, err
	}
	fp := sha256.Sum256(pub)
	suite := SyntheticSuite{Kind: "sonaops.io/SyntheticCases/v1", BundleDigest: digest, Signer: "sha256:" + hex.EncodeToString(fp[:]), Cases: []SyntheticAssertion{}}
	for _, api := range b.APIs {
		req := api.Definition.PublicRequest
		add := func(scenario, field, message string) {
			suite.Cases = append(suite.Cases, SyntheticAssertion{api.Key, scenario, field, message})
		}
		var required []string
		for area, params := range map[string]map[string]Parameter{"path": req.Path, "query": req.Query, "header": req.Headers} {
			for name, param := range params {
				if param.Required {
					required = append(required, area+"."+name)
				}
			}
		}
		// Do not rely on map iteration order when multiple fields are absent.
		if len(required) == 1 {
			add("missing-parameter", required[0], "required parameter is missing")
		}
		if len(required) > 0 {
			continue
		}
		if _, declared := req.Query["__synthetic_unknown"]; !declared {
			add("unknown-query", "query", "unknown request parameter")
		}
		switch {
		case req.Raw != nil:
			add("raw-json", "body", "raw request cannot contain a JSON value")
			if req.BodyRequired {
				add("missing-body", "body", "required raw body is missing")
			}
		case req.Body == nil:
			add("unexpected-body", "body", "request body is not declared")
		case req.BodyRequired && len(req.Body.Default) == 0 && req.Body.Reference == nil:
			add("missing-body", "body", "required request body is missing")
		}
	}
	slices.SortFunc(suite.Cases, func(a, b SyntheticAssertion) int {
		return strings.Compare(a.APIKey+"/"+a.Scenario, b.APIKey+"/"+b.Scenario)
	})
	return suite, nil
}

func SignBundleCases(b APIBundle, private ed25519.PrivateKey) (SignedSuite, error) {
	var out SignedSuite
	if len(private) != ed25519.PrivateKeySize {
		return out, errors.New("expected Ed25519 private key")
	}
	if err := b.Validate(); err != nil {
		return out, err
	}
	suite, err := syntheticSuite(b, private.Public().(ed25519.PublicKey))
	if err != nil {
		return out, err
	}
	payload, err := CanonicalConfigJSON(suite)
	if err != nil {
		return out, err
	}
	out = SignedSuite{suite, base64.StdEncoding.EncodeToString(ed25519.Sign(private, payload))}
	if encoded, err := CanonicalConfigJSON(out); err != nil || len(encoded) > MaxSignedCases {
		return SignedSuite{}, errors.New("synthetic suite exceeds size limit")
	}
	return out, nil
}

func BundleTrustKey(raw []byte) (ed25519.PublicKey, error) {
	invalid := errors.New("expected one Ed25519 public key")
	block, rest := pem.Decode(raw)
	if block == nil || block.Type != "PUBLIC KEY" || len(rest) != 0 {
		return nil, invalid
	}
	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	pub, ok := key.(ed25519.PublicKey)
	if err != nil || !ok {
		return nil, invalid
	}
	return pub, nil
}

func VerifyBundleCases(b APIBundle, raw []byte, pub ed25519.PublicKey) (SyntheticSuite, error) {
	invalid := errors.New("bundle signature or synthetic assertions could not be verified")
	var doc SignedSuite
	if len(raw) > MaxSignedCases || len(pub) != ed25519.PublicKeySize || DecodeDocument(raw, &doc) != nil {
		return SyntheticSuite{}, invalid
	}
	signature, err := base64.StdEncoding.Strict().DecodeString(doc.Signature)
	if err != nil || base64.StdEncoding.EncodeToString(signature) != doc.Signature {
		return SyntheticSuite{}, invalid
	}
	payload, err := CanonicalConfigJSON(doc.Suite)
	if err != nil || !ed25519.Verify(pub, payload, signature) {
		return SyntheticSuite{}, invalid
	}
	expected, err := syntheticSuite(b, pub)
	if err != nil || expected.Kind != doc.Suite.Kind || expected.Signer != doc.Suite.Signer || expected.BundleDigest != doc.Suite.BundleDigest || doc.Suite.Cases == nil || !slices.Equal(expected.Cases, doc.Suite.Cases) {
		return SyntheticSuite{}, invalid
	}
	return expected, nil
}
