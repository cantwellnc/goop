// A database error quotes the failing row, and the usual wrap-and-log prints it.
package driverecho

import (
	"context"
	"log/slog"

	trialingest "github.com/cantwellnc/goop/trial/ingest/trial"
	"github.com/cantwellnc/goop/trial/adapted/repo"
)

func Leak(ctx context.Context, s *repo.SQL, r trialingest.Record) {
	if err := s.Save(ctx, r); err != nil {
		slog.Error("save failed", "err", err)
	}
}
