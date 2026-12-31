// Package sqlrowclean is the same repository read through ingest/sqlrow. It lives outside
// the ingest tree and uses no database/sql Scan, so phicheck reports nothing (exit 0).
package sqlrowclean

import (
	"context"
	"database/sql"

	"github.com/cantwellnc/goop/ingest/grant"
	"github.com/cantwellnc/goop/ingest/sqlrow"
	"github.com/cantwellnc/goop/trusted/phi"
	"github.com/cantwellnc/goop/trusted/sinklib"
)

type Patient struct {
	ID   string
	Name phi.Sensitive[string]
}

// Get names the reviewed grant the name column was written under (ingest/grant).
func Get(ctx context.Context, db *sql.DB, id string) (p Patient, err error) {
	rows, err := sqlrow.Query(ctx, sinklib.OnDB(db), `SELECT id, name FROM patients WHERE id = ?`, sinklib.ArgString(id))
	if err != nil {
		return p, err
	}
	defer rows.Close()
	if !rows.Next() {
		return p, sql.ErrNoRows
	}
	err = rows.Scan(sqlrow.String(&p.ID), sqlrow.PHIString(&p.Name, "[withheld]", grant.Stored))
	return p, err
}
