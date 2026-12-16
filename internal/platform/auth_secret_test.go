package platform

import (
	"bytes"
	"testing"
)

func TestAuthSecretIsBoundToProfileVersionAndKind(t *testing.T) {
	master := bytes.Repeat([]byte{1}, 32)
	raw := []byte(`{"token":"sensitive"}`)
	sealed, e := SealAuthSecret(master, "up", "profile", "version", "bearer", raw)
	if e != nil {
		t.Fatal(e)
	}
	opened, e := OpenAuthSecret(master, "up", "profile", "version", "bearer", sealed)
	if e != nil || !bytes.Equal(opened, raw) {
		t.Fatal(e)
	}
	for _, v := range [][4]string{{"other", "profile", "version", "bearer"}, {"up", "other", "version", "bearer"}, {"up", "profile", "other", "bearer"}, {"up", "profile", "version", "basic"}} {
		if _, e = OpenAuthSecret(master, v[0], v[1], v[2], v[3], sealed); e == nil {
			t.Fatal("credential context substitution accepted")
		}
	}
}
