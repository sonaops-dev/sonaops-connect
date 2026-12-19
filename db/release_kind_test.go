package db_test

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	database "github.com/sonaops/sonaops-connect/db"
	"github.com/sonaops/sonaops-connect/internal/contract"
)

func TestReleaseKindContractMatchesDatabaseAndConsole(t *testing.T) {
	baseline, err := database.Migrations.ReadFile("migrations/00001_platform.sql")
	if err != nil {
		t.Fatal(err)
	}
	console, err := os.ReadFile("../web/console/src/releaseKinds.ts")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{}
	for _, kind := range contract.ReleaseKinds() {
		want = append(want, string(kind))
	}
	slices.Sort(want)

	table := regexp.MustCompile(`(?s)CREATE TABLE gateway\.versions \((.*?)\n\);`).FindSubmatch(baseline)
	if len(table) != 2 {
		t.Fatal("missing release table")
	}
	constraint := regexp.MustCompile(`CHECK \(kind IN \(([^)]+)\)\)`).FindSubmatch(table[1])
	if len(constraint) != 2 {
		t.Fatal("missing release kind constraint")
	}
	var sqlKinds, consoleKinds []string
	for _, kind := range strings.Split(string(constraint[1]), ",") {
		sqlKinds = append(sqlKinds, strings.Trim(strings.TrimSpace(kind), "'"))
	}
	for _, kind := range regexp.MustCompile(`(?m)^  ([a-z_]+): 'versions\.changeKind[A-Za-z]+',`).FindAllSubmatch(console, -1) {
		consoleKinds = append(consoleKinds, string(kind[1]))
	}
	slices.Sort(sqlKinds)
	slices.Sort(consoleKinds)
	if !slices.Equal(sqlKinds, want) || !slices.Equal(consoleKinds, want) {
		t.Fatalf("release kinds differ: contract=%v database=%v console=%v", want, sqlKinds, consoleKinds)
	}
}
