package platform

import (
	"bytes"
	"testing"
)

func TestUpstreamKeyAuthenticatedEncryption(t *testing.T) {
	master, signing := GenerateUpstreamKey(), GenerateUpstreamKey()
	const upstreamID, keyID = "upstream", "key"
	first, err := SealUpstreamKey(master, upstreamID, keyID, signing)
	if err != nil {
		t.Fatal(err)
	}
	second, err := SealUpstreamKey(master, upstreamID, keyID, signing)
	if err != nil || bytes.Equal(first, second) || bytes.Contains(first, signing) {
		t.Fatal("ciphertext must use a fresh nonce and hide the signing key")
	}
	got, err := OpenUpstreamKey(master, upstreamID, keyID, first)
	if err != nil || !bytes.Equal(got, signing) {
		t.Fatal("failed to decrypt the signing key")
	}
	if _, err := OpenUpstreamKey(master, upstreamID, "other-key", first); err == nil {
		t.Fatal("accepted ciphertext for another key")
	}
	if _, err := OpenUpstreamKey(master, "other-upstream", keyID, first); err == nil {
		t.Fatal("accepted ciphertext for another upstream")
	}
	first[len(first)-1] ^= 1
	if _, err := OpenUpstreamKey(master, upstreamID, keyID, first); err == nil {
		t.Fatal("accepted modified ciphertext")
	}
}
