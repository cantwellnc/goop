package phi

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
)

func TestEqual(t *testing.T) {
	a := New("Patient/1", "", AllowOnly(SinkLog))
	b := New("Patient/1", "x", nil) // policy and default are not compared
	c := New("Patient/2", "", AllowOnly(SinkLog))
	if !Equal(a, b) || Equal(a, c) || !Equal(a, a) {
		t.Fatal("Equal compares the wrong thing")
	}
	var z Sensitive[string]
	if Equal(a, z) || !Equal(z, New("", "", nil)) {
		t.Fatal("a zero Sensitive must equal the zero value and nothing else")
	}
	if !Equal(New(int64(7), 0, nil), New(int64(7), 1, nil)) {
		t.Fatal("Equal on int64")
	}
}

func resetKey(t *testing.T) {
	pseudonymKey.Store(nil)
	t.Cleanup(func() { pseudonymKey.Store(nil) })
}

func TestPseudonym(t *testing.T) {
	resetKey(t)
	s := New("Patient/jane", "", nil) // the policy does not matter: the token reveals nothing
	if _, err := Pseudonym(s); !errors.Is(err, ErrNoPseudonymKey) {
		t.Fatalf("before a key: want ErrNoPseudonymKey, got %v", err)
	}
	if err := SetPseudonymKey(make([]byte, 31)); !errors.Is(err, ErrShortPseudonymKey) {
		t.Fatalf("short key: got %v", err)
	}
	key := []byte(strings.Repeat("k", 32))
	if err := SetPseudonymKey(key); err != nil {
		t.Fatal(err)
	}
	key[0] = 'X' // the key was copied
	if err := SetPseudonymKey(key); !errors.Is(err, ErrPseudonymKeyAlreadySet) {
		t.Fatalf("second key: got %v", err)
	}
	tok, err := Pseudonym(s)
	if err != nil {
		t.Fatal(err)
	}
	m := hmac.New(sha256.New, []byte(strings.Repeat("k", 32)))
	m.Write([]byte("Patient/jane"))
	if want := hex.EncodeToString(m.Sum(nil)[:16]); tok != want {
		t.Fatalf("token %s, want %s", tok, want)
	}
	if len(tok) != 32 || strings.Contains(tok, "jane") {
		t.Fatalf("bad token %q", tok)
	}
	same, _ := Pseudonym(New("Patient/jane", "d", AllowOnly(SinkLog)))
	other, _ := Pseudonym(New("Patient/john", "", nil))
	if same != tok || other == tok {
		t.Fatal("tokens must be stable per value and differ between values")
	}
}
