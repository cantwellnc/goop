// Package dbsink is the team's attempt at its own trusted sink: unwrap PHI
// only to bind it to a database parameter.
package dbsink

import (
	"context"
	"database/sql"

	"github.com/cantwellnc/goop/trusted/phi"
)

const SinkDB phi.Sink = "database"

func Exec(ctx context.Context, db *sql.DB, q, id string, v phi.Sensitive[string]) error {
	_, err := db.ExecContext(ctx, q, id, phi.Concretize(v, SinkDB))
	return err
}
