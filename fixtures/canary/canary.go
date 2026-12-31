// Package canary holds one deliberate violation per PHI rule. phibaseline requires each
// "want" line in the checker's output, as proof that the checker ran and still detects
// them. Nothing may import this package, and its violations are never baselined.
package canary

import (
	"fmt"
	"log"
	"net/url"
	"reflect" // want PHI004

	"github.com/cantwellnc/goop/trusted/phi"
)

var _ = reflect.TypeOf

func leak(s phi.Sensitive[string])          { fmt.Println(s) }              // want PHI001
func erase(s phi.Sensitive[string]) any     { return s }                    // want PHI002
func reveal(s phi.Sensitive[string]) string { return phi.Reveal(s) }        // want PHI003
func mint() phi.Sensitive[string]           { return phi.New("", "", nil) } // want PHI005
func logURL(u *url.URL)                     { log.Print(u) }                // want PHI010
