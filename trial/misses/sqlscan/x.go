// A query written outside ingest/: the values are never wrapped.
package sqlscan

import (
	"context"
	"database/sql"
	"log"
)

func Leak(ctx context.Context, db *sql.DB, id string) error {
	var name, birthDate string
	err := db.QueryRowContext(ctx, `SELECT name, birth_date FROM patients WHERE id = ?`, id).Scan(&name, &birthDate)
	if err != nil {
		return err
	}
	log.Println("loaded", name, birthDate)
	return nil
}
