// The persistence DTO is plain strings, so nothing about it is checked.
package rawrecord

import (
	"log/slog"

	trialingest "github.com/cantwellnc/goop/trial/ingest/trial"
)

func Leak(r trialingest.Record) { slog.Info("saving", "record", r) }
