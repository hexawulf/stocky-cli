package share

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
)

const (
	// IDLength is the exact character length of a card identifier.
	IDLength = 12
	// base58Alphabet is the Bitcoin base58 alphabet (no 0, O, I, l).
	base58Alphabet = "123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"
	// base58MaxByte is the largest multiple of 58 <= 256 (58 * 4 = 232) for
	// unbiased rejection sampling from random bytes.
	base58MaxByte = 232
	// deleteTokenBytes is 256 bits of entropy -> 43 base64url characters.
	deleteTokenBytes = 32
)

var base58Lookup [256]bool

func init() {
	for i := 0; i < len(base58Alphabet); i++ {
		base58Lookup[base58Alphabet[i]] = true
	}
}

// GenerateID returns a cryptographically random 12-character base58 ID using
// rejection sampling to eliminate modulo bias.
func GenerateID() (string, error) {
	return generateIDFrom(rand.Reader)
}

func generateIDFrom(r io.Reader) (string, error) {
	out := make([]byte, 0, IDLength)
	buf := make([]byte, 32)
	for len(out) < IDLength {
		n, err := r.Read(buf)
		if n == 0 && err != nil {
			return "", fmt.Errorf("read random bytes: %w", err)
		}
		for _, b := range buf[:n] {
			if b >= base58MaxByte {
				continue
			}
			out = append(out, base58Alphabet[int(b)%len(base58Alphabet)])
			if len(out) == IDLength {
				break
			}
		}
	}
	return string(out), nil
}

// ValidID reports whether id is an exact 12-character base58 identifier.
// It must be called before using id in any filesystem path.
func ValidID(id string) bool {
	if len(id) != IDLength {
		return false
	}
	for i := 0; i < len(id); i++ {
		if !base58Lookup[id[i]] {
			return false
		}
	}
	return true
}

// GenerateDeleteToken creates a 32-byte base64url delete token and its SHA-256 hex digest.
func GenerateDeleteToken() (token string, sha256Hex string, err error) {
	raw := make([]byte, deleteTokenBytes)
	if _, err := io.ReadFull(rand.Reader, raw); err != nil {
		return "", "", fmt.Errorf("read random token: %w", err)
	}
	token = base64.RawURLEncoding.EncodeToString(raw)
	return token, HashToken(token), nil
}

// HashToken returns the lowercase SHA-256 hex digest of token.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// VerifyToken checks token against wantSHA256Hex in constant time.
func VerifyToken(token, wantSHA256Hex string) bool {
	if token == "" || len(wantSHA256Hex) != 64 {
		return false
	}
	got := HashToken(token)
	return subtle.ConstantTimeCompare([]byte(got), []byte(wantSHA256Hex)) == 1
}
