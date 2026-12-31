// The plain version of the handler in fixtures/httphandler: PHI-bearing struct to an encoder.
package httpplain

import (
	"encoding/json"
	"html/template"
	"net/http"

	"github.com/cantwellnc/goop/trusted/phi"
)

type Patient struct {
	Name phi.Sensitive[string]
	Ward string
}

func asJSON(w http.ResponseWriter, p Patient) { json.NewEncoder(w).Encode(p) } // want PHI001

func asHTML(w http.ResponseWriter, p Patient) {
	template.Must(template.New("p").Parse("{{.Ward}}")).Execute(w, p) // want PHI001
}
