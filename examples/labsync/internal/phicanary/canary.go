// Package phicanary holds one deliberate violation per rule the gate requires. Nothing
// imports it. See goop's docs/18-adoption.md, step 5.
package phicanary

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
