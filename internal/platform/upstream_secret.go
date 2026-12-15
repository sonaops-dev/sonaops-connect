package platform

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"strings"
)

func ReadUpstreamMasterKey(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.New("could not read upstream master key file")
	}
	key, err := hex.DecodeString(strings.TrimSpace(string(data)))
	if err != nil || len(key) != 32 {
		return nil, errors.New("upstream master key must contain 32 hex-encoded bytes")
	}
	return key, nil
}

func SealUpstreamKey(master []byte, upstreamID, keyID string, value []byte) ([]byte, error) {
	box, err := upstreamKeyCipher(master, value)
	if err != nil {
		return nil, err
	}
	return box.Seal(nil, nil, value, upstreamKeyContext(upstreamID, keyID)), nil
}

func OpenUpstreamKey(master []byte, upstreamID, keyID string, ciphertext []byte) ([]byte, error) {
	if len(ciphertext) != 60 {
		return nil, errors.New("invalid upstream key ciphertext")
	}
	box, err := upstreamKeyCipher(master, master)
	if err != nil {
		return nil, err
	}
	return box.Open(nil, nil, ciphertext, upstreamKeyContext(upstreamID, keyID))
}

func upstreamKeyCipher(master, value []byte) (cipher.AEAD, error) {
	if len(master) != 32 || len(value) != 32 {
		return nil, errors.New("upstream master and signing keys must be 32 bytes")
	}
	block, err := aes.NewCipher(master)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func upstreamKeyContext(upstreamID, keyID string) []byte {
	return []byte("sonaops:upstream-signing:v1\x00" + upstreamID + "\x00" + keyID)
}

// GenerateUpstreamKey returns an independent 256-bit signing key.
func GenerateUpstreamKey() []byte {
	key := make([]byte, 32)
	rand.Read(key)
	return key
}
