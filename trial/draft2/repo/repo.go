// Package repo persists patients through the database sink. Rewrite of trial/draft/repo.
package repo

import (
	"context"
	"database/sql"
	"errors"
	"github.com/cantwellnc/goop/ingest/grant"
	"slices"
	"strings"
	"sync"

	"github.com/cantwellnc/goop/ingest/sqlrow"
	"github.com/cantwellnc/goop/trial/ingest/trial2"
	"github.com/cantwellnc/goop/trial/patient"
	"github.com/cantwellnc/goop/trusted/sinklib"
)

var ErrNotFound = errors.New("patient not found")

type Repository interface {
	Save(ctx context.Context, p patient.Patient) error
	Get(ctx context.Context, id string) (patient.Patient, error)
	ByWard(ctx context.Context, ward string) ([]patient.Patient, error)
}

type SQL struct{ DB sinklib.DB }

var _ Repository = (*SQL)(nil)

func (r *SQL) Save(ctx context.Context, p patient.Patient) error {
	_, err := r.DB.Exec(ctx,
		`INSERT INTO patients (id, ward, mrn, name, birth_date, phone, diagnosis) VALUES (?,?,?,?,?,?,?)`,
		sinklib.ArgString(p.ID), sinklib.ArgString(p.Ward),
		sinklib.ArgPHI(p.MRN), sinklib.ArgPHI(p.Name), sinklib.ArgPHI(p.BirthDate),
		sinklib.ArgPHI(p.Phone), sinklib.ArgPHI(p.Diagnosis))
	return err // sanitized by sinklib when an argument is PHI
}

func (r *SQL) Get(ctx context.Context, id string) (patient.Patient, error) {
	rows, err := sqlrow.Query(ctx, r.DB,
		`SELECT ward, mrn, name, birth_date, phone, diagnosis FROM patients WHERE id = ?`, sinklib.ArgString(id))
	if err != nil {
		return patient.Patient{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return patient.Patient{}, err
		}
		return patient.Patient{}, ErrNotFound
	}
	p := patient.Patient{ID: id}
	err = rows.Scan(sqlrow.String(&p.Ward),
		sqlrow.PHIString(&p.MRN, trial2.Placeholder, grant.Served),
		sqlrow.PHIString(&p.Name, trial2.Placeholder, grant.Served),
		sqlrow.PHIString(&p.BirthDate, trial2.Placeholder, grant.Stored),
		sqlrow.PHIString(&p.Phone, trial2.Placeholder, grant.Stored),
		sqlrow.PHIString(&p.Diagnosis, trial2.Placeholder, grant.Served))
	if err != nil {
		return patient.Patient{}, err
	}
	return p, rows.Err()
}

func (r *SQL) ByWard(ctx context.Context, ward string) ([]patient.Patient, error) {
	rows, err := sqlrow.Query(ctx, r.DB,
		`SELECT id, mrn, name, birth_date, phone, diagnosis FROM patients WHERE ward = ?`, sinklib.ArgString(ward))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []patient.Patient
	for rows.Next() {
		p := patient.Patient{Ward: ward}
		if err := rows.Scan(sqlrow.String(&p.ID),
			sqlrow.PHIString(&p.MRN, trial2.Placeholder, grant.Served),
			sqlrow.PHIString(&p.Name, trial2.Placeholder, grant.Served),
			sqlrow.PHIString(&p.BirthDate, trial2.Placeholder, grant.Stored),
			sqlrow.PHIString(&p.Phone, trial2.Placeholder, grant.Stored),
			sqlrow.PHIString(&p.Diagnosis, trial2.Placeholder, grant.Served)); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// OnDB wraps a handle for the repository.
func OnDB(db *sql.DB) *SQL { return &SQL{DB: sinklib.OnDB(db)} }

// Memory is the in-memory implementation used in local development.
type Memory struct {
	sync.RWMutex
	byID map[string]patient.Patient
}

var _ Repository = (*Memory)(nil)

func NewMemory() *Memory { return &Memory{byID: map[string]patient.Patient{}} }

func (m *Memory) Save(_ context.Context, p patient.Patient) error {
	m.Lock()
	defer m.Unlock()
	m.byID[p.ID] = p
	sinklib.Log("saved", sinklib.Str("id", p.ID))
	return nil
}

func (m *Memory) Get(_ context.Context, id string) (patient.Patient, error) {
	m.RLock()
	defer m.RUnlock()
	p, ok := m.byID[id]
	if !ok {
		return patient.Patient{}, ErrNotFound
	}
	return p, nil
}

func (m *Memory) ByWard(_ context.Context, ward string) ([]patient.Patient, error) {
	m.RLock()
	defer m.RUnlock()
	var out []patient.Patient
	for _, p := range m.byID {
		if p.Ward == ward {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(a, b patient.Patient) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}
