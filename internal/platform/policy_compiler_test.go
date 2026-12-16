package platform

import (
	"context"
	"encoding/json"
	"strconv"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
)

type policyCompilerFixture struct {
	compiler string
	policy   []byte
	hash     string
}

func (f policyCompilerFixture) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	panic("unexpected exec")
}
func (f policyCompilerFixture) Query(context.Context, string, ...any) (pgx.Rows, error) {
	panic("unexpected query")
}
func (f policyCompilerFixture) QueryRow(context.Context, string, ...any) pgx.Row { return f }
func (f policyCompilerFixture) Scan(dest ...any) error {
	*dest[0].(*int64) = 1
	*dest[1].(*string) = strconv.Itoa(contract.SnapshotSchemaVersion)
	*dest[2].(*[]byte) = f.policy
	*dest[3].(*string) = f.hash
	*dest[4].(*string) = f.compiler
	return nil
}
func TestIdentityPolicyProjectionRequiresReviewedCompiler(t *testing.T) {
	raw, err := contract.EncodeSnapshot(contract.Snapshot{Policy: contract.DefaultRuntimePolicy()})
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		PolicyHash string `json:"policy_hash"`
		Payload    struct {
			Policy json.RawMessage `json:"policy"`
		} `json:"payload"`
	}
	if err = json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	fixture := policyCompilerFixture{compiler: contract.CompilerDigest(), policy: doc.Payload.Policy, hash: doc.PolicyHash}
	if _, _, err = ReadOperatingPolicy(context.Background(), store.New(fixture)); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{"", "sha256:wrong"} {
		fixture.compiler = invalid
		if _, _, err = ReadOperatingPolicy(context.Background(), store.New(fixture)); err == nil {
			t.Fatal("identity accepted mismatched compiler projection")
		}
	}
}
