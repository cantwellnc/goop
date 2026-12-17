// Package plainscan reads a PHI column with plain database/sql. Before PHI007 phicheck
// reported nothing here (exit 0): the destinations are *string and the checker cannot
// know the column holds PHI. Every Scan below is now reported.
package plainscan

import (
	"context"
	"database/sql"
)

type Patient struct {
	ID   string
	Name string // PHI, read raw
}

func Get(ctx context.Context, db *sql.DB, id string) (p Patient, err error) {
	row := db.QueryRowContext(ctx, `SELECT id, name FROM patients WHERE id = ?`, id)
	err = row.Scan(&p.ID, &p.Name) // want PHI007
	return p, err
}

func List(ctx context.Context, db *sql.DB) (out []Patient, err error) {
	rows, err := db.QueryContext(ctx, `SELECT id, name FROM patients`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p Patient
		if err := rows.Scan(&p.ID, &p.Name); err != nil { // want PHI007
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Another spelling of the same call: a method value, then a method expression.
func Alias(rows *sql.Rows) error {
	var s string
	scan := rows.Scan // want PHI007
	if err := scan(&s); err != nil {
		return err
	}
	return (*sql.Rows).Scan(rows, &s) // want PHI007
}

// A wrapper type that embeds *sql.Rows promotes Scan; the call is still the same method.
type wrapped struct{ *sql.Rows }

func (w wrapped) Name() (s string, err error) {
	err = w.Scan(&s) // want PHI007
	return s, err
}
