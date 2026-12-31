// The same repository written by hand with plain database/sql. Every database/sql
// call that touches a Sensitive value is a PHI001: the driver is outside the trusted
// set, and the value would go in as `any` and be refused (or, with a driver that
// accepts it, be stored as the struct's guts).
package bad

import (
	"context"
	"database/sql"

	"github.com/cantwellnc/goop/trusted/phi"
)

type Patient struct {
	ID   string
	Name phi.Sensitive[string]
}

func Save(ctx context.Context, db *sql.DB, p Patient) error {
	_, err := db.ExecContext(ctx, `INSERT INTO patients (id, name) VALUES (?, ?)`, p.ID, p.Name) // want PHI001
	return err
}

func Get(ctx context.Context, db *sql.DB, id string) (p Patient, err error) {
	row := db.QueryRowContext(ctx, `SELECT id, name FROM patients WHERE id = ?`, id)
	err = row.Scan(&p.ID, &p.Name) // want PHI001
	return p, err
}
