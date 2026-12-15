// Package authhash verifies password hashes preserved from the former Node.js
// application. New passwords use go.laravel.com/hash, and legacy hashes are
// upgraded after a successful login.
package authhash

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"strings"

	"golang.org/x/crypto/scrypt"
	"golang.org/x/text/unicode/norm"
)

const (
	scryptN      = 16384
	scryptR      = 16
	scryptP      = 1
	scryptKeyLen = 64
)

func Hash(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	saltText := hex.EncodeToString(salt)
	key, err := derive(password, saltText)
	if err != nil {
		return "", err
	}
	return saltText + ":" + hex.EncodeToString(key), nil
}

func Verify(encoded, password string) bool {
	salt, expectedHex, ok := strings.Cut(encoded, ":")
	if !ok || salt == "" || expectedHex == "" {
		return false
	}
	expected, err := hex.DecodeString(expectedHex)
	if err != nil {
		return false
	}
	actual, err := derive(password, salt)
	if err != nil || len(actual) != len(expected) {
		return false
	}
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

func derive(password, salt string) ([]byte, error) {
	key, err := scrypt.Key(
		[]byte(norm.NFKC.String(password)),
		[]byte(salt),
		scryptN, scryptR, scryptP, scryptKeyLen,
	)
	if err != nil {
		return nil, fmt.Errorf("derive password key: %w", err)
	}
	return key, nil
}
