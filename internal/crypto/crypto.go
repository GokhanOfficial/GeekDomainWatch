package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
)

const prefix = "enc:v1:"

var errSecret = errors.New("invalid encrypted setting")

func gcm(key []byte) (cipher.AEAD, error) {
	if len(key) != 32 {
		return nil, errSecret
	}
	b, e := aes.NewCipher(key)
	if e != nil {
		return nil, errSecret
	}
	return cipher.NewGCMWithRandomNonce(b)
}

func Seal(key []byte, s string) (string, error) {
	a, e := gcm(key)
	if e != nil {
		return "", e
	}
	return prefix + base64.StdEncoding.EncodeToString(a.Seal(nil, nil, []byte(s), nil)), nil
}

func Open(key []byte, s string) (string, error) {
	a, e := gcm(key)
	if e != nil || !strings.HasPrefix(s, prefix) {
		return "", errSecret
	}
	b, e := base64.StdEncoding.DecodeString(s[len(prefix):])
	if e != nil {
		return "", errSecret
	}
	v, e := a.Open(nil, nil, b, nil)
	if e != nil {
		return "", errSecret
	}
	return string(v), nil
}

func Hash(s string) string { b := sha256.Sum256([]byte(s)); return hex.EncodeToString(b[:]) }

func Mask(token string) string {
	id, secret, ok := strings.Cut(token, ":")
	if !ok || len(secret) <= 4 {
		return "***"
	}
	return id + ":***" + secret[len(secret)-4:]
}
