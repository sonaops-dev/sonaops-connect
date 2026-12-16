package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

const (
	passwordMin          = 8
	passwordMax          = 1024
	passwordMemory       = 19 * 1024
	passwordIterations   = 2
	passwordParallelism  = 1
	passwordSaltSize     = 16
	passwordKeySize      = 32
	passwordHashPrefix   = "$argon2id$v=19$m=19456,t=2,p=1$"
	temporaryPasswordTTL = 24 * time.Hour
)

var (
	passwordWorkers     = make(chan struct{}, 4)
	errPasswordTooLong  = errors.New("This password is too long. Try a shorter one.")
	errPasswordInvalid  = errors.New("Enter a valid password.")
	errPasswordTooShort = errors.New("Use at least " + strconv.Itoa(passwordMin) + " characters.")
)

func validatePassword(password string) error {
	switch {
	case len(password) > passwordMax:
		return errPasswordTooLong
	case !utf8.ValidString(password):
		return errPasswordInvalid
	case utf8.RuneCountInString(password) < passwordMin:
		return errPasswordTooShort
	}
	return nil
}

func passwordHash(password string) ([]byte, error) {
	if err := validatePassword(password); err != nil {
		return nil, err
	}
	salt := make([]byte, passwordSaltSize)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	key := derivePasswordKey(password, salt)
	defer clear(key)
	return []byte(passwordHashPrefix + base64.RawStdEncoding.EncodeToString(salt) + "$" + base64.RawStdEncoding.EncodeToString(key)), nil
}

func checkPassword(hash []byte, password string) bool {
	if len(password) > passwordMax {
		return false
	}
	body, ok := strings.CutPrefix(string(hash), passwordHashPrefix)
	if !ok {
		return false
	}
	saltText, keyText, ok := strings.Cut(body, "$")
	if !ok || len(saltText) != base64.RawStdEncoding.EncodedLen(passwordSaltSize) ||
		len(keyText) != base64.RawStdEncoding.EncodedLen(passwordKeySize) {
		return false
	}
	salt, saltErr := base64.RawStdEncoding.Strict().DecodeString(saltText)
	expected, keyErr := base64.RawStdEncoding.Strict().DecodeString(keyText)
	if saltErr != nil || keyErr != nil {
		return false
	}
	defer clear(expected)
	actual := derivePasswordKey(password, salt)
	defer clear(actual)
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

func derivePasswordKey(password string, salt []byte) []byte {
	passwordWorkers <- struct{}{}
	defer func() { <-passwordWorkers }()
	return argon2.IDKey([]byte(password), salt, passwordIterations, passwordMemory, passwordParallelism, passwordKeySize)
}
