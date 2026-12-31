// Package store keeps patients and lab results in SQL through goop's database
// sink: PHI is bound with sinklib.ArgPHI and read back with sqlrow.PHIString under
// grant.Stored, the grant the adapter sealed it with.
package store

import (
	"context"
	"database/sql"
	"errors"

	"example.com/labsync/internal/fhirlabs"
	"github.com/cantwellnc/goop/ingest/fhir"
	"github.com/cantwellnc/goop/ingest/grant"
	"github.com/cantwellnc/goop/ingest/sqlrow"
	"github.com/cantwellnc/goop/trusted/phi"
	"github.com/cantwellnc/goop/trusted/sinklib"
)

// readGrant is the grant values are read back under. It must match the grant the
// fhirlabs client seals with (grant.Stored): clinician UI and this database, not
// API responses, because labsync serves no records.
const readGrant = grant.Stored

const withheld = "[withheld]"

const schema = `
CREATE TABLE IF NOT EXISTS patients (
	id         TEXT PRIMARY KEY,
	mrn        TEXT,
	family     TEXT,
	given      TEXT,
	birth_date TEXT
);
CREATE TABLE IF NOT EXISTS results (
	id         TEXT PRIMARY KEY,
	patient_id TEXT NOT NULL REFERENCES patients(id),
	version_id TEXT NOT NULL,
	status     TEXT NOT NULL,
	loinc      TEXT NOT NULL,
	unit       TEXT NOT NULL,
	issued     TEXT NOT NULL,
	value      TEXT,
	band       TEXT NOT NULL
);`

// Store is the labsync database.
type Store struct {
	raw *sql.DB
	db  sinklib.DB
}

// Open wraps an opened database and creates the schema.
func Open(ctx context.Context, raw *sql.DB) (*Store, error) {
	if _, err := raw.ExecContext(ctx, schema); err != nil {
		return nil, err
	}
	return &Store{raw: raw, db: sinklib.OnDB(raw)}, nil
}

// HasPatient reports whether a patient row exists.
func (s *Store) HasPatient(ctx context.Context, id string) (bool, error) {
	rows, err := sqlrow.Query(ctx, s.db, `SELECT COUNT(*) FROM patients WHERE id = ?`, sinklib.ArgString(id))
	if err != nil {
		return false, err
	}
	defer rows.Close()
	var n int64
	if rows.Next() {
		if err := rows.Scan(sqlrow.Int(&n)); err != nil {
			return false, err
		}
	}
	return n > 0, rows.Err()
}

func phiArg(s phi.Sensitive[string]) sinklib.Arg {
	if phi.Equal(s, phi.Sensitive[string]{}) {
		return sinklib.ArgNull()
	}
	return sinklib.ArgPHI(s)
}

// PutPatient inserts or replaces a patient.
func (s *Store) PutPatient(ctx context.Context, p fhir.Patient) error {
	mrn, _ := p.MRN()
	var family, given phi.Sensitive[string]
	if len(p.Names) > 0 {
		family = p.Names[0].Family
		if len(p.Names[0].Given) > 0 {
			given = p.Names[0].Given[0]
		}
	}
	_, err := s.db.Exec(ctx, `INSERT INTO patients (id, mrn, family, given, birth_date) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET mrn = excluded.mrn, family = excluded.family, given = excluded.given, birth_date = excluded.birth_date`,
		sinklib.ArgString(p.ID), phiArg(mrn), phiArg(family), phiArg(given), phiArg(p.BirthDate))
	return err
}

// Stored is what the database holds for one result.
type Stored struct {
	VersionID string
	Status    string
	Value     phi.Sensitive[string]
	Band      fhirlabs.Band
}

// ErrNotFound means no row.
var ErrNotFound = errors.New("store: not found")

// Result reads one stored result.
func (s *Store) Result(ctx context.Context, id string) (Stored, error) {
	rows, err := sqlrow.Query(ctx, s.db, `SELECT version_id, status, COALESCE(value, ''), band FROM results WHERE id = ?`, sinklib.ArgString(id))
	if err != nil {
		return Stored{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return Stored{}, err
		}
		return Stored{}, ErrNotFound
	}
	var r Stored
	var band string
	if err := rows.Scan(sqlrow.String(&r.VersionID), sqlrow.String(&r.Status),
		sqlrow.PHIString(&r.Value, withheld, readGrant), sqlrow.String(&band)); err != nil {
		return Stored{}, err
	}
	r.Band = fhirlabs.Band(band)
	return r, nil
}

// PutResult inserts or replaces a result.
func (s *Store) PutResult(ctx context.Context, o fhirlabs.Observation) error {
	_, err := s.db.Exec(ctx, `INSERT INTO results (id, patient_id, version_id, status, loinc, unit, issued, value, band)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET version_id = excluded.version_id, status = excluded.status, loinc = excluded.loinc,
			unit = excluded.unit, issued = excluded.issued, value = excluded.value, band = excluded.band`,
		sinklib.ArgString(o.ID), sinklib.ArgString(o.PatientID), sinklib.ArgString(o.VersionID),
		sinklib.ArgString(o.Status), sinklib.ArgString(o.LOINC), sinklib.ArgString(o.Unit),
		sinklib.ArgString(o.Issued), phiArg(o.Value), sinklib.ArgString(string(o.Band)))
	return err
}

// Close closes the database.
func (s *Store) Close() error { return s.raw.Close() }
