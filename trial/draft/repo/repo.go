// Package repo persists patients over database/sql, written as a first draft.
package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"

	trialingest "github.com/cantwellnc/goop/trial/ingest/trial"
	"github.com/cantwellnc/goop/trial/patient"
)

var ErrNotFound = errors.New("patient not found")

type Repository interface {
	Save(ctx context.Context, p patient.Patient) error
	Get(ctx context.Context, id string) (patient.Patient, error)
	ByWard(ctx context.Context, ward string) ([]patient.Patient, error)
}

type SQL struct{ DB *sql.DB }

var _ Repository = (*SQL)(nil)

func (r *SQL) Save(ctx context.Context, p patient.Patient) error {
	_, err := r.DB.ExecContext(ctx,
		`INSERT INTO patients (id, ward, mrn, name, birth_date, phone, diagnosis) VALUES (?,?,?,?,?,?,?)`,
		p.ID, p.Ward, p.MRN, p.Name, p.BirthDate, p.Phone, p.Diagnosis)
	if err != nil {
		return fmt.Errorf("save patient %+v: %w", p, err)
	}
	return nil
}

func (r *SQL) Get(ctx context.Context, id string) (patient.Patient, error) {
	p := patient.Patient{ID: id}
	err := r.DB.QueryRowContext(ctx,
		`SELECT ward, mrn, name, birth_date, phone, diagnosis FROM patients WHERE id = ?`, id).
		Scan(&p.Ward, &p.MRN, &p.Name, &p.BirthDate, &p.Phone, &p.Diagnosis)
	if errors.Is(err, sql.ErrNoRows) {
		return patient.Patient{}, ErrNotFound
	}
	if err != nil {
		return patient.Patient{}, fmt.Errorf("get patient %s: %w", id, err)
	}
	return p, nil
}

func (r *SQL) ByWard(ctx context.Context, ward string) ([]patient.Patient, error) {
	rows, err := r.DB.QueryContext(ctx,
		`SELECT id, mrn, name, birth_date, phone, diagnosis FROM patients WHERE ward = ?`, ward)
	if err != nil {
		return nil, fmt.Errorf("list ward %s: %w", ward, err)
	}
	defer rows.Close()
	var out []patient.Patient
	for rows.Next() {
		var rec trialingest.Record
		if err := rows.Scan(&rec.ID, &rec.MRN, &rec.Name, &rec.BirthDate, &rec.Phone, &rec.Diagnosis); err != nil {
			return nil, fmt.Errorf("scan ward %s: %w", ward, err)
		}
		rec.Ward = ward
		out = append(out, trialingest.Wrap(rec))
	}
	return out, rows.Err()
}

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
	slog.Debug("saved", "patient", p)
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
