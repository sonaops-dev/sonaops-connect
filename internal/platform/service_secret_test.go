package platform

import (
	"bytes"
	"testing"
)

func TestServiceKeyAuthenticatedEncryption(t *testing.T) {
	master, signing := GenerateServiceKey(), GenerateServiceKey()
	const serviceID, keyID = "service", "key"
	first, err := SealServiceKey(master, serviceID, keyID, signing)
	if err != nil {
		t.Fatal(err)
	}
	second, err := SealServiceKey(master, serviceID, keyID, signing)
	if err != nil || bytes.Equal(first, second) || bytes.Contains(first, signing) {
		t.Fatal("ciphertext must use a fresh nonce and hide the signing key")
	}
	got, err := OpenServiceKey(master, serviceID, keyID, first)
	if err != nil || !bytes.Equal(got, signing) {
		t.Fatal("failed to decrypt the signing key")
	}
	if _, err := OpenServiceKey(master, serviceID, "other-key", first); err == nil {
		t.Fatal("accepted ciphertext for another key")
	}
	if _, err := OpenServiceKey(master, "other-service", keyID, first); err == nil {
		t.Fatal("accepted ciphertext for another service")
	}
	first[len(first)-1] ^= 1
	if _, err := OpenServiceKey(master, serviceID, keyID, first); err == nil {
		t.Fatal("accepted modified ciphertext")
	}
}
