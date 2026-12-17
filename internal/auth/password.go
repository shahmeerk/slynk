// Package auth provides password hashing, signed sessions, CSRF tokens and login rate limiting.
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

// Hashes look like: argon2id.<memKiB>.<time>.<threads>.<salt>.<key>
// They deliberately avoid '$' so they survive .env files and Docker Compose interpolation.
const (
	prefix  = "argon2id"
	memKiB  = 19456 // OWASP minimum for argon2id
	timeN   = 2
	threads = 1
	keyLen  = 32
	saltLen = 16
)

var b64 = base64.RawURLEncoding

// HashPassword returns an encoded argon2id hash of pw.
func HashPassword(pw string) (string, error) {
	if len(pw) < 8 {
		return "", errors.New("password must be at least 8 characters")
	}
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(pw), salt, timeN, memKiB, threads, keyLen)
	return fmt.Sprintf("%s.%d.%d.%d.%s.%s", prefix, memKiB, timeN, threads, b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

// ValidHash reports whether encoded is a well-formed hash.
func ValidHash(encoded string) bool {
	_, _, _, _, _, err := parse(encoded)
	return err == nil
}

// VerifyPassword checks pw against an encoded hash in constant time.
func VerifyPassword(encoded, pw string) bool {
	m, t, p, salt, want, err := parse(encoded)
	if err != nil {
		return false
	}
	got := argon2.IDKey([]byte(pw), salt, t, m, p, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

func parse(encoded string) (m, t uint32, p uint8, salt, key []byte, err error) {
	parts := strings.Split(encoded, ".")
	if len(parts) != 6 || parts[0] != prefix {
		return 0, 0, 0, nil, nil, errors.New("unrecognised password hash")
	}
	mm, e1 := strconv.ParseUint(parts[1], 10, 32)
	tt, e2 := strconv.ParseUint(parts[2], 10, 32)
	pp, e3 := strconv.ParseUint(parts[3], 10, 8)
	salt, e4 := b64.DecodeString(parts[4])
	key, e5 := b64.DecodeString(parts[5])
	if errors.Join(e1, e2, e3, e4, e5) != nil || mm < 8 || mm > 1<<20 || tt < 1 || tt > 10 || pp < 1 || len(salt) < 8 || len(key) < 16 {
		return 0, 0, 0, nil, nil, errors.New("unrecognised password hash")
	}
	return uint32(mm), uint32(tt), uint8(pp), salt, key, nil
}
