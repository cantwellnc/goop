// A pseudonym key written in the source can be read by anyone with the repository,
// who can then link or forge every pseudonym (PHI003), including as a fallback for a
// missing environment variable.
package main

import (
	"crypto/rand"
	"os"

	"github.com/cantwellnc/goop/trusted/phi"
)

const devKey = "0123456789abcdef0123456789abcdef"

func literal() error { return phi.SetPseudonymKey([]byte("0123456789abcdef0123456789abcdef")) } // want PHI003

func named() error { return phi.SetPseudonymKey([]byte(devKey)) } // want PHI003

func fallback() error {
	key := []byte(os.Getenv("PSEUDONYM_KEY"))
	if len(key) == 0 {
		key = []byte("journeyd-default-pseudonym-key-0001")
	}
	return phi.SetPseudonymKey(key) // want PHI003
}

// From the environment, failing when absent, or random per process: fine.
func fromEnv() error { return phi.SetPseudonymKey([]byte(os.Getenv("PSEUDONYM_KEY"))) }

func random() error {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return err
	}
	return phi.SetPseudonymKey(key)
}

func main() {
	_, _, _, _, _ = literal(), named(), fallback(), fromEnv(), random()
}
