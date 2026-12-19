package server

import (
	"encoding/json"
	"os"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

type bundleSource struct {
	Signer string `json:"signer"`
	Digest string `json:"digest"`
	Count  int    `json:"count"`
}
type syntheticCase struct {
	Key        string         `json:"case_key"`
	Definition caseDefinition `json:"definition"`
}

// A deployment with a trust anchor requires a detached file. Removing the
// signature must never downgrade a signed import to an unsigned one.
func (s *service) verifySource(in bundlePlanInput) (*contract.SyntheticSuite, error) {
	if s.bundleTrustFile == "" && in.SignedCases == nil {
		return nil, nil
	}
	invalid := bundleInputError("A trusted bundle signature and matching synthetic suite are required")
	if s.bundleTrustFile == "" || in.SignedCases == nil {
		return nil, invalid
	}
	raw, err := os.ReadFile(s.bundleTrustFile)
	if err != nil {
		return nil, invalid
	}
	trust, err := contract.BundleTrustKey(raw)
	if err != nil {
		return nil, invalid
	}
	verified, err := contract.VerifyBundleCases(in.Bundle, []byte(*in.SignedCases), trust)
	if err != nil {
		return nil, invalid
	}
	return &verified, nil
}

func (meta *bundleChangeDocument) attachSuite(out *apiChangePreview) {
	suite := meta.verified
	if suite == nil {
		return
	}
	out.Source = &bundleSource{suite.Signer, suite.BundleDigest, len(suite.Cases)}
	byID := map[string]string{}
	for _, item := range meta.resolved {
		byID[item.Route.ID] = item.Key
	}
	for i := range out.Candidates {
		c := &out.Candidates[i]
		for _, a := range suite.Cases {
			if a.APIKey != byID[c.APIID] {
				continue
			}
			input := &caseInput{}
			switch a.Scenario {
			case "unknown-query":
				input.Query = map[string][]string{"__synthetic_unknown": {"1"}}
			case "unexpected-body", "raw-json":
				input.Body = json.RawMessage(`{}`)
			}
			c.Synthetic = append(c.Synthetic, syntheticCase{"synthetic." + a.Scenario, caseDefinition{Input: input, Expectation: caseExpectation{Kind: "validation_error", Validation: &sampleValidation{Field: a.Field, Message: a.Message}}}})
		}
	}
}
