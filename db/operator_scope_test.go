package db_test

import (
	_ "embed"
	"regexp"
	"slices"
	"testing"

	database "github.com/sonaops/sonaops-connect/db"
	"github.com/sonaops/sonaops-connect/internal/contract"
)

//go:embed tests/operators.sql
var operatorInvariantSQL string

func TestOperatorSQLScopeRegistryMatchesManagementContract(t *testing.T) {
	baseline, err := database.Migrations.ReadFile("migrations/00001_platform.sql")
	if err != nil {
		t.Fatal(err)
	}
	function := regexp.MustCompile(`(?s)CREATE FUNCTION auth\.valid_operator_scopes\(candidate text\[\]\).*?AS \$function\$(.*?)\$function\$`).FindSubmatch(baseline)
	if len(function) != 2 {
		t.Fatal("missing operator scope constraint function")
	}
	whitelist := regexp.MustCompile(`ARRAY\[([^]]*)\]::text\[\]`).FindSubmatch(function[1])
	if len(whitelist) != 2 {
		t.Fatal("missing SQL scope whitelist")
	}
	entries := regexp.MustCompile(`'([^']+)'`).FindAllSubmatch(whitelist[1], -1)
	actual := make([]string, 0, len(entries))
	for _, entry := range entries {
		actual = append(actual, string(entry[1]))
	}
	expected := contract.ManagementScopes()
	slices.Sort(actual)
	slices.Sort(expected)
	if !slices.Equal(actual, expected) {
		t.Fatalf("SQL and management scope catalogs differ\nSQL=%v\ncontract=%v", actual, expected)
	}
	fixture := regexp.MustCompile(`full_catalog text\[\]:=ARRAY\[([^]]*)\]`).FindStringSubmatch(operatorInvariantSQL)
	if len(fixture) != 2 {
		t.Fatal("missing full-catalog SQL integration fixture")
	}
	literals := regexp.MustCompile(`'([^']+)'`).FindAllStringSubmatch(fixture[1], -1)
	fullCatalog := make([]string, 0, len(literals))
	for _, literal := range literals {
		fullCatalog = append(fullCatalog, literal[1])
	}
	slices.Sort(fullCatalog)
	if !slices.Equal(fullCatalog, expected) {
		t.Fatalf("full-catalog database fixture does not cover every contract scope: %v", fullCatalog)
	}
}
