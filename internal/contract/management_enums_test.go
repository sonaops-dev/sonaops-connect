package contract_test

import (
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	database "github.com/sonaops/sonaops-connect/db"
	"github.com/sonaops/sonaops-connect/internal/contract"
)

func TestAPICatalogSQLMatchesManagementEnums(t *testing.T) {
	baseline, err := database.Migrations.ReadFile("migrations/00001_platform.sql")
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := os.ReadFile("../../db/queries/catalog.sql")
	if err != nil {
		t.Fatal(err)
	}
	evidence := sqlSection(t, string(baseline), "CREATE FUNCTION management.api_test_evidence_status(", "REVOKE ALL ON FUNCTION management.api_test_evidence_status(")
	list := sqlSection(t, string(catalog), "-- name: ListAPISummaries", "-- name: GetAPIPublication")
	detail := sqlSection(t, string(catalog), "-- name: GetAPIPublication", ";")
	for _, test := range []struct {
		name   string
		sql    string
		enum   reflect.Type
		absent bool
	}{
		{"summary evidence", evidence, reflect.TypeFor[contract.TestEvidenceStatus](), false},
		{"catalog publication", sqlCaseBefore(t, list, "END AS status"), reflect.TypeFor[contract.APIPublicationStatus](), false},
		{"detail publication", sqlCaseBefore(t, detail, "END::text AS publication_status"), reflect.TypeFor[contract.APIPublicationStatus](), false},
		{"publish blocker", sqlCaseBefore(t, list, "END::text AS publish_blocker"), reflect.TypeFor[contract.APIPublishBlocker](), true},
	} {
		t.Run(test.name, func(t *testing.T) {
			output := regexp.MustCompile(`\b(?:THEN|ELSE)\s+'([^']*)'`)
			var got []string
			for _, result := range output.FindAllStringSubmatch(test.sql, -1) {
				got = append(got, result[1])
			}
			var want []string
			for _, enum := range contract.ManagementEnums() {
				if enum.Type == test.enum {
					want = enum.Values
					break
				}
			}
			if len(want) == 0 {
				t.Fatalf("%v has no management enum", test.enum)
			}
			if test.absent {
				want = append(want, "")
			}
			slices.Sort(got)
			slices.Sort(want)
			if got = slices.Compact(got); !slices.Equal(got, want) {
				t.Fatalf("SQL outputs %q but the wire contract allows %q", got, want)
			}
		})
	}
}

func sqlSection(t *testing.T, source, start, end string) string {
	t.Helper()
	_, section, ok := strings.Cut(source, start)
	if !ok {
		t.Fatalf("missing SQL start %q", start)
	}
	section, _, ok = strings.Cut(section, end)
	if !ok {
		t.Fatalf("missing SQL end %q", end)
	}
	return section
}

func sqlCaseBefore(t *testing.T, source, column string) string {
	t.Helper()
	before, _, ok := strings.Cut(source, column)
	start := strings.LastIndex(before, "CASE")
	if !ok || start < 0 {
		t.Fatalf("missing SQL case for %s", column)
	}
	return before[start:]
}
