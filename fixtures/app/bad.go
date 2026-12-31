package app

import (
	"encoding/json"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"reflect"

	"github.com/cantwellnc/goop/trusted/phi"
	"github.com/cantwellnc/goop/trusted/sinklib"
)

type Patient struct {
	Name phi.Sensitive[string]
	mrn  phi.Sensitive[string]
	Ward string
}

var _ = reflect.TypeOf

func h1(p Patient)                      { fmt.Println(p) }
func h2(p Patient)                      { slog.Info("seen", "patient", p) }
func h3(p Patient)                      { log.Printf("%v", p.Name) }
func h4(p Patient) error                { return fmt.Errorf("bad: %v", p.mrn) }
func h5(p Patient)                      { var a any = p; _ = a }
func h6(p Patient) []any                { return []any{p.Name} }
func h7(p Patient) string               { return phi.Reveal(p.Name) }
func h7b(p Patient) string              { return phi.Concretize(p.Name, phi.SinkClinicianUI) }
func h10(w http.ResponseWriter, p Patient) { json.NewEncoder(w).Encode(p) }
func h13(p Patient)                     { send(p) }
func send(v any)                        { fmt.Println(v) }
func h14(ch chan any, p Patient)        { ch <- p }

// OK below
func ok1(p Patient) { sinklib.Log("seen", sinklib.Str("ward", p.Ward)) }
func ok2(p Patient) { sinklib.Log("seen", sinklib.PHI("name", p.Name)) }
func ok3(p Patient) { process(p) }
func process(p Patient) { sinklib.Log("p", sinklib.PHI("n", p.Name)) }
