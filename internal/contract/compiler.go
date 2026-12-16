package contract

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// CompilerDigest identifies the exact interpretation and resource limits of a
// revision. Releases bind this value alongside the source contract digest.
func CompilerDigest() string {
	manifest := struct {
		Contract                                              string
		CEL                                                   string
		ExpressionCost                                        uint64
		ExpressionBytes, SchemaDepth, SchemaNodes, ArrayItems int
	}{"sonaops-contract-v1", "github.com/google/cel-go@v0.27.0", ExpressionCostLimit, ExpressionMaxBytes, maxSchemaDepth, maxSchemaNodes, maxArrayItems}
	data, _ := json.Marshal(manifest)
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}
