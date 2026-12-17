// Package example is a repository written the way an application team would write
// it against the database sink. It lives under ingest/ because it chooses policies
// (phi.AllowOnly), which only ingestion code may do. Code outside ingest/ uses the
// Repository and never sees a raw value.
package example

import (
	"context"
	"database/sql"

	"goop/ingest/sqlrow"
	"goop/trusted/phi"
	"goop/trusted/sinklib"
)

// Patient mixes plain and PHI fields. Name and Phone are Sensitive, so the type
// cannot be printed or passed to untrusted code with its values.
type Patient struct {
	ID    string
	Ward  string
	Name  phi.Sensitive[string]
	Phone phi.Sensitive[string]
}

// The boundary decision: who may see each field. The database sink is listed
// because the repository itself writes these values back.
func contactPolicy() phi.Policy { return phi.AllowOnly(phi.SinkClinicianUI, phi.SinkDatabase) }

// NewPatient is the ingestion point for a patient arriving from outside.
func NewPatient(id, ward, name, phone string) Patient {
	return Patient{
		ID:    id,
		Ward:  ward,
		Name:  phi.New(name, "[withheld]", contactPolicy()),
		Phone: phi.New(phone, "[withheld]", contactPolicy()),
	}
}

type Repository struct{ db sinklib.DB }

func NewRepository(db *sql.DB) *Repository { return &Repository{db: sinklib.OnDB(db)} }

const insertSQL = `INSERT INTO patients (id, ward, name, phone) VALUES (?, ?, ?, ?)`

func (r *Repository) Save(ctx context.Context, p Patient) error {
	_, err := r.db.Exec(ctx, insertSQL,
		sinklib.ArgString(p.ID),
		sinklib.ArgString(p.Ward),
		sinklib.ArgPHI(p.Name),
		sinklib.ArgPHI(p.Phone),
	)
	return err
}

const selectSQL = `SELECT id, ward, name, phone FROM patients WHERE id = ?`

// Get returns the patient, or sql.ErrNoRows.
func (r *Repository) Get(ctx context.Context, id string) (Patient, error) {
	rows, err := sqlrow.Query(ctx, r.db, selectSQL, sinklib.ArgString(id))
	if err != nil {
		return Patient{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return Patient{}, err
		}
		return Patient{}, sql.ErrNoRows
	}
	var p Patient
	err = rows.Scan(
		sqlrow.String(&p.ID),
		sqlrow.String(&p.Ward),
		sqlrow.PHIString(&p.Name, "[withheld]", contactPolicy()),
		sqlrow.PHIString(&p.Phone, "[withheld]", contactPolicy()),
	)
	if err != nil {
		return Patient{}, err
	}
	return p, rows.Err()
}

// FindByPhone looks a patient up by a Sensitive phone number: the value is bound
// as a query argument without the caller holding it.
func (r *Repository) FindByPhone(ctx context.Context, phone phi.Sensitive[string]) (id string, err error) {
	rows, err := sqlrow.Query(ctx, r.db, `SELECT id FROM patients WHERE phone = ?`, sinklib.ArgPHI(phone))
	if err != nil {
		return "", err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return "", err
		}
		return "", sql.ErrNoRows
	}
	if err := rows.Scan(sqlrow.String(&id)); err != nil {
		return "", err
	}
	return id, rows.Err()
}
