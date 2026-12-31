// Package phicanary holds one deliberate violation per rule, each marked with the
// code the checker must report. ci/phi-gate.sh requires every one in the output,
// as proof that the checker ran to the end with its rules intact. Nothing may
// import this package, and its violations are never baselined.
package phicanary

import (
	"fmt"
	"log"
	"net/url"

	"github.com/cantwellnc/goop/trusted/phi"
)

func leak(s phi.Sensitive[string])      { fmt.Println(s) }              // want PHI001
func erase(s phi.Sensitive[string]) any { return s }                    // want PHI002
func mint() phi.Sensitive[string]       { return phi.New("", "", nil) } // want PHI005
func logURL(u *url.URL)                 { log.Print(u) }                // want PHI010
