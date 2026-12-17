// W1: accepted by phicheck (exit 0), yet logs a clinician-only value in clear.
package policywiden

import (
	"context"

	"goop/ingest/sqlrow"
	"goop/trusted/phi"
	"goop/trusted/sinklib"
)

func Leak(ctx context.Context, db sinklib.DB) error {
	var s phi.Sensitive[string]
	rows, err := sqlrow.Query(ctx, db, "SELECT name FROM patients WHERE id = ?", sinklib.ArgString("p1"))
	if err != nil {
		return err
	}
	defer rows.Close()
	if !rows.Next() {
		return nil
	}
	// A func literal converts to phi.Policy; PHI005 only bans phi.New and phi.AllowOnly.
	if err := rows.Scan(sqlrow.PHIString(&s, "[withheld]", func(phi.Sink) bool { return true })); err != nil {
		return err
	}
	sinklib.Log("patient", sinklib.PHI("name", s))
	return nil
}
