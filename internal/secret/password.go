// Package secret keeps the machine's identity and passwords.
package secret

import (
	"crypto/rand"
	"errors"
	"math/big"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// alphabet leaves out characters that are easy to confuse: 0/o, 1/l/i.
const alphabet = "23456789abcdefghjkmnpqrstuvwxyz"

// MinDefaultLen is the shortest default password allowed.
const MinDefaultLen = 8

// ErrTooShort is returned by SetDefault.
var ErrTooShort = errors.New("Mật khẩu mặc định cần ít nhất 8 ký tự")

// RandomPassword returns a fresh 8-character password.
func RandomPassword() string {
	b := make([]byte, 8)
	for i := range b {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			panic(err)
		}
		b[i] = alphabet[n.Int64()]
	}
	return string(b)
}

// Normalize makes the same password typed with different Vietnamese input
// methods (precomposed or combining accents) compare equal.
func Normalize(s string) string { return strings.TrimSpace(norm.NFC.String(s)) }

func validDefault(s string) bool { return utf8.RuneCountInString(s) >= MinDefaultLen }
