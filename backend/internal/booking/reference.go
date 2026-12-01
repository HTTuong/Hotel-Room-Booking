package booking

import (
	"crypto/rand"
	"strings"
)

// A booking reference is the short code a guest uses to look up or cancel a
// booking, e.g. "K7MPQ2XA". It replaces the database id in the public API:
// ids are guessable (1, 2, 3...), so anyone could cancel anyone's booking.
//
// The alphabet has 32 characters and leaves out 0/O and 1/I, which look alike
// when read aloud or copied by hand. 8 characters give 32^8 ≈ 1.1 trillion
// codes, so a guess is very unlikely to hit a real booking.
const (
	referenceAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	ReferenceLength   = 8
)

// NewReference returns a random booking reference from crypto/rand.
// 256 is a multiple of 32, so `b % 32` picks every character equally often.
func NewReference() string {
	b := make([]byte, ReferenceLength)
	_, _ = rand.Read(b) // crypto/rand.Read never returns an error since Go 1.24
	for i := range b {
		b[i] = referenceAlphabet[int(b[i])%len(referenceAlphabet)]
	}
	return string(b)
}

// NormalizeReference upper-cases and trims a reference typed by a user and
// reports whether it has a valid shape.
func NormalizeReference(s string) (string, bool) {
	s = strings.ToUpper(strings.TrimSpace(s))
	if len(s) != ReferenceLength {
		return "", false
	}
	for _, c := range s {
		if !strings.ContainsRune(referenceAlphabet, c) {
			return "", false
		}
	}
	return s, true
}
