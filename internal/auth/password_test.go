package auth

import (
	"bytes"
	"strings"
	"testing"
)

func TestPasswordHashUsesArgon2idAndUniqueSalt(t *testing.T) {
	password := "松石海岛 春风蓝"
	first, err := passwordHash(password)
	if err != nil {
		t.Fatal(err)
	}
	second, err := passwordHash(password)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(first, []byte("$argon2id$v=19$m=19456,t=2,p=1$")) || bytes.Equal(first, second) {
		t.Fatal("unexpected hash encoding or repeated salt")
	}
	if !checkPassword(first, password) || !checkPassword(second, password) ||
		checkPassword(first, password+"a") || checkPassword(first[:len(first)-2], password) {
		t.Fatal("password verification returned an unexpected result")
	}
	if _, err := passwordHash(strings.Repeat("汉", 7)); err == nil {
		t.Fatal("accepted a password under eight characters")
	}
	if err := validatePassword("12345678"); err != nil {
		t.Fatalf("rejected an eight-character numeric password: %v", err)
	}
	if _, err := passwordHash(strings.Repeat("x", 1025)); err == nil {
		t.Fatal("accepted a password over 1024 bytes")
	}
	limit := strings.Repeat("x", 1024)
	hash, err := passwordHash(limit)
	if err != nil || !checkPassword(hash, limit) {
		t.Fatal("failed to accept password at the supported maximum")
	}
}
