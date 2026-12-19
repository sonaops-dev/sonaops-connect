package server

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

func signTestSuite(t *testing.T, b contract.APIBundle) (string, string) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "trust.pem")
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: key}), 0600); err != nil {
		t.Fatal(err)
	}
	signed, err := contract.SignBundleCases(b, priv)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(signed)
	if err != nil {
		t.Fatal(err)
	}
	return path, string(data)
}
func TestBundleCasesRejectTampering(t *testing.T) {
	b := fixtureBundle()
	path, doc := signTestSuite(t, b)
	target := &service{bundleTrustFile: path}
	in := bundlePlanInput{Bundle: b, SignedCases: &doc}
	if _, err := target.verifySource(in); err != nil {
		t.Fatal(err)
	}
	if _, err := target.verifySource(bundlePlanInput{Bundle: b}); err == nil {
		t.Fatal("unsigned accepted with required trust")
	}
	if _, err := (&service{}).verifySource(in); err == nil {
		t.Fatal("self-asserted trust")
	}
	_, other := signTestSuite(t, b)
	for _, bad := range []string{other, "", strings.Replace(doc, "unknown-query", "unknown-parameter", 1), `{"evidence":{},` + doc[1:], `{"signature":"",` + doc[1:]} {
		in.SignedCases = &bad
		if _, err := target.verifySource(in); err == nil {
			t.Fatal("invalid signed file accepted")
		}
	}
	in.SignedCases = &doc
	in.Bundle.Groups[0].Name += " changed"
	if _, err := target.verifySource(in); err == nil {
		t.Fatal("accepted signature covering another bundle")
	}
}

func testSignedImport(t *testing.T, ctx context.Context, target *service, in bundlePlanInput) {
	t.Helper()
	path, data := signTestSuite(t, in.Bundle)
	target.bundleTrustFile = path
	defer func() { target.bundleTrustFile = "" }()
	in.SignedCases = &data
	preview, err := target.planBundleImport(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := target.getAPIChangeSet(ctx, preview.ID)
	if err != nil || plan.Source == nil || plan.Source.Count != 2 || len(plan.Candidates) != 1 || len(plan.Candidates[0].Synthetic) != 2 {
		t.Fatalf("missing source or assertions: %v", err)
	}
	c := plan.Candidates[0]
	checkCoverage := func(want string) {
		cells, err := target.readCoverage(ctx, coverageQuery{plan.ID, c.APIID})
		if err != nil {
			t.Fatal(err)
		}
		for _, cell := range cells {
			if cell.Scenario == "validation" && cell.Status == want {
				return
			}
		}
		t.Fatalf("missing synthetic coverage %s: %+v", want, cells)
	}
	checkCoverage("not_run")
	if _, err := target.reviewCandidates(ctx, plan.ID, plan.Revision); err == nil {
		t.Fatal("transferred evidence")
	}
	for _, entry := range c.Synthetic {
		result, err := target.runCase(ctx, plan.ID, caseRequest{APIID: c.APIID, CaseKey: entry.Key, Source: caseSource{Kind: "inline", Definition: &entry.Definition}})
		if err != nil || !result.Passed || result.Evidence == nil || result.Evidence.SuccessfulCase {
			t.Fatalf("replay %s failed: %+v %v", entry.Key, result, err)
		}
	}
	if _, err := target.reviewCandidates(ctx, plan.ID, plan.Revision); err == nil {
		t.Fatal("negative assertions replaced positive evidence")
	}
	checkCoverage("passed")
}
