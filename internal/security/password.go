package security

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// Parameter default Argon2id (OWASP / PRD Bab 14.2).
const (
	argonMemory  uint32 = 32 * 1024 // 32 MiB — aman dan responsif di server/laptop kecil
	argonTime    uint32 = 2
	argonThreads uint8  = 2
	argonKeyLen  uint32 = 32
	argonSaltLen int    = 16
)

var errInvalidHashFormat = errors.New("format hash password tidak valid")

// HashPassword mengenkripsi kata sandi memakai Argon2id dengan salt acak per pengguna (format PHC).
func HashPassword(password string) (string, error) {
	return hashPasswordWithParams(password, argonMemory, argonTime, argonThreads, argonKeyLen)
}

func hashPasswordWithParams(password string, memory, timeCost uint32, threads uint8, keyLen uint32) (string, error) {
	if len(password) < 8 {
		return "", errors.New("kata sandi minimal 8 karakter")
	}
	if len(password) > 128 {
		return "", errors.New("kata sandi maksimal 128 karakter")
	}

	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("gagal membuat salt acak: %w", err)
	}

	hash := argon2.IDKey([]byte(password), salt, timeCost, memory, threads, keyLen)
	b64Salt := base64.RawStdEncoding.EncodeToString(salt)
	b64Hash := base64.RawStdEncoding.EncodeToString(hash)

	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, memory, timeCost, threads, b64Salt, b64Hash), nil
}

// VerifyPassword membandingkan password teks biasa dengan hash Argon2id secara constant-time.
func VerifyPassword(password, encodedHash string) (bool, error) {
	parts := strings.Split(encodedHash, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, errInvalidHashFormat
	}

	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false, errInvalidHashFormat
	}

	var memory, timeCost uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &timeCost, &threads); err != nil {
		return false, errInvalidHashFormat
	}
	if memory == 0 || timeCost == 0 || threads == 0 {
		return false, errInvalidHashFormat
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false, errInvalidHashFormat
	}
	expectedHash, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(expectedHash) == 0 {
		return false, errInvalidHashFormat
	}

	computed := argon2.IDKey([]byte(password), salt, timeCost, memory, threads, uint32(len(expectedHash)))
	return subtle.ConstantTimeCompare(computed, expectedHash) == 1, nil
}
