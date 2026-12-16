package contract

import (
	"strings"
	"testing"
)

func TestDeveloperIdentityLengthCountsUnicodeCodePoints(t *testing.T) {
	name := strings.Repeat("星", 120)
	note := strings.Repeat("记", 4000)
	if !ValidDeveloperIdentity(name, "organization", note) {
		t.Fatal("Unicode text at the stated field limits should be accepted")
	}
	for _, entry := range []struct{ name, note string }{
		{name + "星", note},
		{name, note + "记"},
	} {
		if ValidDeveloperIdentity(entry.name, "organization", entry.note) {
			t.Fatal("text over its field limit should be rejected")
		}
	}
}
