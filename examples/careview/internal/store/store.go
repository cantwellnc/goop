// Package store is careview's repository layer. Handlers depend on the PatientRepo
// interface; SQLRepo implements it on database/sql through goop's database sink
// (sinklib.DB for writes, sqlrow for reads).
package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"example.com/careview/internal/chart"
	"github.com/cantwellnc/goop/ingest/grant"
	"github.com/cantwellnc/goop/ingest/sqlrow"
	"github.com/cantwellnc/goop/trusted/sinklib"
)

// ErrNotFound is returned when no patient has the requested id.
var ErrNotFound = errors.New("store: not found")

// PatientRepo is what the HTTP layer needs from storage.
type PatientRepo interface {
	Patient(ctx context.Context, id string) (chart.Patient, error)
	ByWard(ctx context.Context, ward string) ([]chart.Patient, error)
	AddNote(ctx context.Context, n chart.Note) error
	Notes(ctx context.Context, patientID string) ([]chart.Note, error)
}

// Grants for values read back from the database. Patient demographics and notes are
// shown on the chart page and returned by the API to authenticated clinicians.
const (
	demographics = grant.Served
	noteText     = grant.Served
)

const withheld = "[withheld]"

type SQLRepo struct{ db sinklib.DB }

var _ PatientRepo = (*SQLRepo)(nil)

func NewSQLRepo(db *sql.DB) *SQLRepo { return &SQLRepo{db: sinklib.OnDB(db)} }

const schema = `
CREATE TABLE IF NOT EXISTS patients (
	id   TEXT PRIMARY KEY,
	ward TEXT NOT NULL,
	name TEXT NOT NULL,
	mrn  TEXT NOT NULL UNIQUE,
	dob  TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS notes (
	id         TEXT PRIMARY KEY,
	patient_id TEXT NOT NULL REFERENCES patients(id),
	author     TEXT NOT NULL,
	category   TEXT NOT NULL,
	body       TEXT NOT NULL,
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS notes_patient ON notes(patient_id, created_at);
`

// Migrate creates the tables.
func Migrate(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, schema)
	return err
}

// Seed inserts synthetic patients for local development and tests.
func Seed(ctx context.Context, db *sql.DB) error {
	d := sinklib.OnDB(db)
	for _, p := range [][5]string{
		{"p1", "4N", "Ada Quill", "MRN-000101", "1950-02-11"},
		{"p2", "4N", "Bram Otterly", "MRN-000102", "1971-09-30"},
		{"p3", "ICU", "Cleo Marsh", "MRN-000103", "1988-12-04"},
	} {
		_, err := d.Exec(ctx, `INSERT OR IGNORE INTO patients (id, ward, name, mrn, dob) VALUES (?, ?, ?, ?, ?)`,
			sinklib.ArgString(p[0]), sinklib.ArgString(p[1]), sinklib.ArgString(p[2]),
			sinklib.ArgString(p[3]), sinklib.ArgString(p[4]))
		if err != nil {
			return err
		}
	}
	return nil
}

const patientCols = `id, ward, name, mrn, dob`

func scanPatient(rows *sqlrow.Rows, p *chart.Patient) error {
	return rows.Scan(
		sqlrow.String(&p.ID),
		sqlrow.String(&p.Ward),
		sqlrow.PHIString(&p.Name, withheld, demographics),
		sqlrow.PHIString(&p.MRN, withheld, demographics),
		sqlrow.PHIString(&p.DOB, withheld, demographics),
	)
}

func (r *SQLRepo) Patient(ctx context.Context, id string) (chart.Patient, error) {
	rows, err := sqlrow.Query(ctx, r.db, `SELECT `+patientCols+` FROM patients WHERE id = ?`, sinklib.ArgString(id))
	if err != nil {
		return chart.Patient{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return chart.Patient{}, err
		}
		return chart.Patient{}, ErrNotFound
	}
	var p chart.Patient
	if err := scanPatient(rows, &p); err != nil {
		return chart.Patient{}, err
	}
	return p, rows.Err()
}

func (r *SQLRepo) ByWard(ctx context.Context, ward string) ([]chart.Patient, error) {
	rows, err := sqlrow.Query(ctx, r.db, `SELECT `+patientCols+` FROM patients WHERE ward = ? ORDER BY id`, sinklib.ArgString(ward))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []chart.Patient
	for rows.Next() {
		var p chart.Patient
		if err := scanPatient(rows, &p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *SQLRepo) AddNote(ctx context.Context, n chart.Note) error {
	_, err := r.db.Exec(ctx,
		`INSERT INTO notes (id, patient_id, author, category, body, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		sinklib.ArgString(n.ID),
		sinklib.ArgString(n.PatientID),
		sinklib.ArgString(n.Author),
		sinklib.ArgString(n.Category),
		sinklib.ArgPHI(n.Text),
		sinklib.ArgInt(n.CreatedAt.UnixMilli()),
	)
	return err
}

func (r *SQLRepo) Notes(ctx context.Context, patientID string) ([]chart.Note, error) {
	rows, err := sqlrow.Query(ctx, r.db,
		`SELECT id, patient_id, author, category, body, created_at FROM notes WHERE patient_id = ? ORDER BY created_at, id`,
		sinklib.ArgString(patientID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []chart.Note
	for rows.Next() {
		var n chart.Note
		var ms int64
		err := rows.Scan(
			sqlrow.String(&n.ID),
			sqlrow.String(&n.PatientID),
			sqlrow.String(&n.Author),
			sqlrow.String(&n.Category),
			sqlrow.PHIString(&n.Text, withheld, noteText),
			sqlrow.Int(&ms),
		)
		if err != nil {
			return nil, err
		}
		n.CreatedAt = time.UnixMilli(ms).UTC()
		out = append(out, n)
	}
	return out, rows.Err()
}
