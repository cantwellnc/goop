// Package phicanary holds one deliberate violation per rule, each marked "want". The
// PHI gate requires every one in the checker's output, which proves the checker ran to
// the end with its rules intact. Nothing may import this package.
package phicanary

import (
	"fmt"
	"log"
	"net/http"
	"net/url"
	"reflect" // want PHI004

	"database/sql"

	"github.com/cantwellnc/goop/trusted/phi"
)

var _ = reflect.TypeOf

func leak(s phi.Sensitive[string])          { fmt.Println(s) }              // want PHI001
func erase(s phi.Sensitive[string]) any     { return s }                    // want PHI002
func reveal(s phi.Sensitive[string]) string { return phi.Reveal(s) }        // want PHI003
func mint() phi.Sensitive[string]           { return phi.New("", "", nil) } // want PHI005
func scan(r *sql.Row, s *string) error      { return r.Scan(s) }            // want PHI007
func body(r *http.Request) any              { return r.Body }               // want PHI008
func logURL(u *url.URL)                     { log.Print(u) }                // want PHI010
