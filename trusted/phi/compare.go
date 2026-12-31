package phi

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sync/atomic"
)

// Equal reports whether a and b hold the same value. Policies and defaults are not
// compared. A zero Sensitive holds T's zero value.
//
// It is unrestricted, and it leaks one bit per call: whether two values are the same.
// That is what record linkage needs (is this encounter the same patient as that
// appointment?), and it reveals no more than a pseudonym does. It cannot be turned
// into a guessing oracle by untrusted code, because only ingest and trusted packages
// can make a Sensitive that holds a chosen value (phi.New is PHI005); the zero value
// is the one exception, so code can learn whether a value is empty.
// Branch on it only to link records, never to choose what to print.
func Equal[T comparable](a, b Sensitive[T]) bool { return Reveal(a) == Reveal(b) }

// Pseudonyms: a keyed, one-way token of a Sensitive string, safe to log, audit and
// use as a map key. Same key and value, same token; without the key a token cannot
// be reversed or tested against a guess, even for low-entropy values such as MRNs.
// The token links records (that is its purpose) but reveals nothing else.

// MinPseudonymKeyLen is the shortest key SetPseudonymKey accepts (256 bits).
const MinPseudonymKeyLen = 32

var pseudonymKey atomic.Pointer[[]byte]

var (
	// ErrNoPseudonymKey is returned by Pseudonym before SetPseudonymKey succeeded.
	ErrNoPseudonymKey = errors.New("phi: no pseudonym key registered")
	// ErrPseudonymKeyAlreadySet is returned by a second SetPseudonymKey.
	ErrPseudonymKeyAlreadySet = errors.New("phi: pseudonym key already registered")
	// ErrShortPseudonymKey is returned for a key shorter than MinPseudonymKeyLen.
	ErrShortPseudonymKey = errors.New("phi: pseudonym key shorter than 32 bytes")
)

// SetPseudonymKey registers the process-wide HMAC key for Pseudonym. The first call
// wins and later calls fail, so code that runs after start-up cannot swap the key
// (which would re-link or forge tokens). The key is copied. Load it from a secret
// store; anyone holding it can test guesses against tokens.
// phicheck restricts it to start-up code (cmd/ or services/), like sinklib.SetLogDestination.
func SetPseudonymKey(key []byte) error {
	if len(key) < MinPseudonymKeyLen {
		return ErrShortPseudonymKey
	}
	k := append([]byte(nil), key...)
	if !pseudonymKey.CompareAndSwap(nil, &k) {
		return ErrPseudonymKeyAlreadySet
	}
	return nil
}

// Pseudonym returns hex(HMAC-SHA256(key, value)[:16]): 32 lowercase hex characters,
// whatever the value's policy. A zero Sensitive gets the token of "".
// It fails only when no key is registered; it never returns an unkeyed hash.
func Pseudonym(s Sensitive[string]) (string, error) {
	k := pseudonymKey.Load()
	if k == nil {
		return "", ErrNoPseudonymKey
	}
	m := hmac.New(sha256.New, *k)
	m.Write([]byte(Reveal(s)))
	return hex.EncodeToString(m.Sum(nil)[:16]), nil
}
