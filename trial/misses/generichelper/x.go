// A generic logging helper. The checker sees []T, not the PHI inside it, and
// runtime redaction does not apply to unexported fields.
package generichelper

import (
	"log"

	"github.com/cantwellnc/goop/trial/patient"
)

type visit struct{ subject patient.Patient }

func debugAll[T any](items []T) { log.Printf("items: %+v", items) }

func Leak(p patient.Patient) { debugAll([]visit{{p}}) }
