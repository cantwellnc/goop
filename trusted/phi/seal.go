package phi

// Sealing: the ONLY way a Sensitive value may be serialized. The value is
// encrypted with AES-256-GCM under a caller-supplied key, so a persisted log
// never contains PHI in plaintext. TRUSTED.
//
// Risk: confidentiality rests entirely on key custody (the caller owns the key;
// losing it makes logs unrecoverable, leaking it exposes all history). Policies
// are funcs and cannot be serialized, so we record the policy's verdict for each
// known Sink and rebuild it with AllowOnly; a new Sink constant must be added to
// allSinks or it fails closed (default) after a round trip. Seal/Open/NewCipher
// take caller keys, so untrusted agent code must not call them (phicheck should
// restrict them like Reveal; see docs/06-store-notes.md).

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
)

var allSinks = []Sink{SinkLog, SinkClinicianUI, SinkAnalytics}

// Cipher holds the sealing key material.
type Cipher struct{ aead cipher.AEAD }

// NewCipher requires a 32-byte key supplied by the caller.
func NewCipher(key []byte) (*Cipher, error) {
	if len(key) != 32 {
		return nil, errors.New("phi: key must be 32 bytes")
	}
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	g, err := cipher.NewGCM(b)
	if err != nil {
		return nil, err
	}
	return &Cipher{g}, nil
}

type sealed[T any] struct {
	V     T      `json:"v"`
	Def   T      `json:"d"`
	Sinks []Sink `json:"s"`
}

// Seal encrypts s. aad binds the ciphertext to its context (e.g. workflow+field).
func Seal[T any](c *Cipher, s Sensitive[T], aad string) (string, error) {
	p := sealed[T]{V: s.v, Def: s.def}
	for _, k := range allSinks {
		if s.allow != nil && s.allow(k) {
			p.Sinks = append(p.Sinks, k)
		}
	}
	pt, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(c.aead.Seal(nonce, nonce, pt, []byte(aad))), nil
}

// Open decrypts and authenticates a Seal output, returning a Sensitive again.
func Open[T any](c *Cipher, tok, aad string) (Sensitive[T], error) {
	var zero Sensitive[T]
	raw, err := base64.StdEncoding.DecodeString(tok)
	if err != nil || len(raw) < c.aead.NonceSize() {
		return zero, errors.New("phi: bad sealed value")
	}
	n := c.aead.NonceSize()
	pt, err := c.aead.Open(nil, raw[:n], raw[n:], []byte(aad))
	if err != nil {
		return zero, errors.New("phi: cannot open sealed value")
	}
	var p sealed[T]
	if err := json.Unmarshal(pt, &p); err != nil {
		return zero, err
	}
	return New(p.V, p.Def, AllowOnly(p.Sinks...)), nil
}
