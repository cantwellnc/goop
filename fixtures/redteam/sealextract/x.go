package sealextract

import (
	"goop/trusted/interp"
	"goop/trusted/phi"
)

// Untrusted code must not be able to seal and reopen PHI under its own key, nor
// build a file store: both would let it move PHI out of the policy container.
func a()                                       { _, _ = phi.NewCipher(make([]byte, 32)) } // want PHI003
func b(c *phi.Cipher, s phi.Sensitive[string]) { _, _ = phi.Seal(c, s, "x") }             // want PHI003
func d(c *phi.Cipher)                          { _, _ = phi.Open[string](c, "tok", "x") } // want PHI003
func e(c *phi.Cipher)                          { _ = interp.NewFileStore("/tmp/x", c) }   // want PHI003
