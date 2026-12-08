package security

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
)

// RandomHex menghasilkan string heksadesimal acak kriptografis sepanjang numBytes*2 karakter.
func RandomHex(numBytes int) (string, error) {
	b := make([]byte, numBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("gagal membaca entropy acak: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// RandomBase64URL menghasilkan token acak aman untuk cookie sesi dan CSRF.
func RandomBase64URL(numBytes int) (string, error) {
	b := make([]byte, numBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("gagal membaca entropy acak: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// HashToken menghasilkan SHA-256 hex agar token sesi mentah tidak pernah tersimpan di database.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// ConstantTimeEqual membandingkan dua string token tanpa kebocoran waktu.
func ConstantTimeEqual(a, b string) bool {
	if len(a) == 0 || len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// EscapeCSVCell mencegah CSV formula injection (=, +, -, @, tab, CR) saat dibuka di Excel/Sheets.
func EscapeCSVCell(val string) string {
	s := strings.ReplaceAll(val, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	if s != "" {
		switch s[0] {
		case '=', '+', '-', '@', '\t':
			s = "'" + s
		}
	}
	return s
}
