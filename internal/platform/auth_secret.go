package platform

import (
	"crypto/aes"
	"crypto/cipher"
	"errors"
)

func SealAuthSecret(master []byte, upstreamID, profileID, versionID, kind string, value []byte) ([]byte, error) {
	if len(master) != 32 || len(value) == 0 || len(value) > 65536 {
		return nil, errors.New("invalid auth secret size")
	}
	b, e := aes.NewCipher(master)
	if e != nil {
		return nil, e
	}
	g, e := cipher.NewGCMWithRandomNonce(b)
	if e != nil {
		return nil, e
	}
	return g.Seal(nil, nil, value, authSecretContext(upstreamID, profileID, versionID, kind)), nil
}

func OpenAuthSecret(master []byte, upstreamID, profileID, versionID, kind string, value []byte) ([]byte, error) {
	if len(master) != 32 || len(value) < 28 || len(value) > 65564 {
		return nil, errors.New("invalid auth ciphertext")
	}
	b, e := aes.NewCipher(master)
	if e != nil {
		return nil, e
	}
	g, e := cipher.NewGCMWithRandomNonce(b)
	if e != nil {
		return nil, e
	}
	return g.Open(nil, nil, value, authSecretContext(upstreamID, profileID, versionID, kind))
}

func authSecretContext(u, p, v, k string) []byte {
	return []byte("sonaops:backend-auth:v1\x00" + u + "\x00" + p + "\x00" + v + "\x00" + k)
}
