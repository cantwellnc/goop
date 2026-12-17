// Package sqlrowclean is the same repository read through ingest/sqlrow. It lives outside
// the ingest tree and uses no database/sql Scan, so phicheck reports nothing (exit 0).
package sqlrowclean

import (
	"context"
	"database/sql"

	"goop/ingest/sqlrow"
	"goop/trusted/phi"
	"goop/trusted/sinklib"
)

type Patient struct {
	ID   string
	Name phi.Sensitive[string]
}

// Get takes the PHI policy as a parameter: choosing one (phi.AllowOnly) is ingest's job.
func Get(ctx context.Context, db *sql.DB, id string, policy phi.Policy) (p Patient, err error) {
	rows, err := sqlrow.Query(ctx, sinklib.OnDB(db), `SELECT id, name FROM patients WHERE id = ?`, sinklib.ArgString(id))
	if err != nil {
		return p, err
	}
	defer rows.Close()
	if !rows.Next() {
		return p, sql.ErrNoRows
	}
	err = rows.Scan(sqlrow.String(&p.ID), sqlrow.PHIString(&p.Name, "[withheld]", policy))
	return p, err
}
