// A generic helper returns its argument as any; the PHI type is gone.
package genericerase

import (
	"log"

	"github.com/cantwellnc/goop/trial/patient"
)

type envelope struct{ data any }

type visit struct{ subject patient.Patient }

func wrap[T any](items []T) envelope { return envelope{data: items} }

func Leak(p patient.Patient) { log.Println(wrap([]visit{{p}}).data) }
