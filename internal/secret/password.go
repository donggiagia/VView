// Package secret keeps the machine's identity and passwords.
package secret

import (
	"crypto/rand"
	"errors"
	"math/big"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// alphabet leaves out characters that are easy to confuse: 0/o, 1/l/i.
const alphabet = "23456789abcdefghjkmnpqrstuvwxyz"

// MinDefaultLen is the shortest default password allowed.
const MinDefaultLen = 8

// ErrTooShort is returned by SetDefault.
var ErrTooShort = errors.New("Mật khẩu mặc định cần ít nhất 8 ký tự")

// ErrEasy is returned by SetDefault for what is tried first.
var ErrEasy = errors.New("Mật khẩu này quá dễ đoán. Chọn mật khẩu khác")

var common = strings.Fields(`password matkhau passw0rd qwerty qwertyuiop asdfghjk asdfghjkl 1q2w3e4r 1qaz2wsx zxcvbnm iloveyou
	teamviewer ultraviewer anydesk vview administrator admin letmein welcome abcd1234 abc12345 a1b2c3d4 anhyeuem yeuem`)

// easy finds passwords a guesser gets to within days: few different
// characters, runs such as 12345678, dates, and common words with digits.
func easy(pw string) bool {
	low := []rune(strings.ToLower(pw))
	seen, steps := map[rune]bool{}, 0
	for i, r := range low {
		seen[r] = true
		if i > 0 && (r-low[i-1] == 1 || low[i-1]-r == 1 || r == low[i-1] || (low[i-1] == '9' && r == '0')) {
			steps++
		}
	}
	if len(seen) < 4 || steps >= len(low)-2 {
		return true
	}
	for _, f := range []string{"02012006", "01022006", "20060102"} {
		if d, err := time.Parse(f, string(low)); err == nil && d.Year() > 1900 && d.Year() < 2100 {
			return true
		}
	}
	core := strings.TrimRight(string(low), "0123456789!@#$.*")
	return slices.Contains(common, string(low)) || slices.Contains(common, core)
}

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
