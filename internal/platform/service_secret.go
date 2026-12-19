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

func ReadServiceMasterKey(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.New("could not read service master key file")
	}
	key, err := hex.DecodeString(strings.TrimSpace(string(data)))
	if err != nil || len(key) != 32 {
		return nil, errors.New("service master key must contain 32 hex-encoded bytes")
	}
	return key, nil
}

func SealServiceKey(master []byte, serviceID, keyID string, value []byte) ([]byte, error) {
	box, err := serviceKeyCipher(master, value)
	if err != nil {
		return nil, err
	}
	return box.Seal(nil, nil, value, serviceKeyContext(serviceID, keyID)), nil
}

func OpenServiceKey(master []byte, serviceID, keyID string, ciphertext []byte) ([]byte, error) {
	if len(ciphertext) != 60 {
		return nil, errors.New("invalid service key ciphertext")
	}
	box, err := serviceKeyCipher(master, master)
	if err != nil {
		return nil, err
	}
	return box.Open(nil, nil, ciphertext, serviceKeyContext(serviceID, keyID))
}

func serviceKeyCipher(master, value []byte) (cipher.AEAD, error) {
	if len(master) != 32 || len(value) != 32 {
		return nil, errors.New("service master and signing keys must be 32 bytes")
	}
	block, err := aes.NewCipher(master)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func serviceKeyContext(serviceID, keyID string) []byte {
	return []byte("sonaops:service-signing:v1\x00" + serviceID + "\x00" + keyID)
}

// GenerateServiceKey returns an independent 256-bit signing key.
func GenerateServiceKey() []byte {
	key := make([]byte, 32)
	rand.Read(key)
	return key
}
