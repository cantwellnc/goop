// Package repo is the persistence layer after making phicheck pass. Nothing
// outside trusted/ can unwrap a phi.Sensitive, so it stores the unwrapped
// ingestion record.
package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	trialingest "github.com/cantwellnc/goop/trial/ingest/trial"
)

var ErrNotFound = errors.New("patient not found")

type Repository interface {
	Save(ctx context.Context, r trialingest.Record) error
	Get(ctx context.Context, id string) (trialingest.Record, error)
	ByWard(ctx context.Context, ward string) ([]trialingest.Record, error)
}

type SQL struct{ DB *sql.DB }

var _ Repository = (*SQL)(nil)

func (s *SQL) Save(ctx context.Context, r trialingest.Record) error {
	_, err := s.DB.ExecContext(ctx,
		`INSERT INTO patients (id, ward, mrn, name, birth_date, phone, diagnosis) VALUES (?,?,?,?,?,?,?)`,
		r.ID, r.Ward, r.MRN, r.Name, r.BirthDate, r.Phone, r.Diagnosis)
	if err != nil {
		return fmt.Errorf("save patient %s: %w", r.ID, err)
	}
	return nil
}

func (s *SQL) Get(ctx context.Context, id string) (trialingest.Record, error) {
	r := trialingest.Record{ID: id}
	err := s.DB.QueryRowContext(ctx,
		`SELECT ward, mrn, name, birth_date, phone, diagnosis FROM patients WHERE id = ?`, id).
		Scan(&r.Ward, &r.MRN, &r.Name, &r.BirthDate, &r.Phone, &r.Diagnosis)
	if errors.Is(err, sql.ErrNoRows) {
		return trialingest.Record{}, ErrNotFound
	}
	if err != nil {
		return trialingest.Record{}, fmt.Errorf("get patient %s: %w", id, err)
	}
	return r, nil
}

func (s *SQL) ByWard(ctx context.Context, ward string) ([]trialingest.Record, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT id, mrn, name, birth_date, phone, diagnosis FROM patients WHERE ward = ?`, ward)
	if err != nil {
		return nil, fmt.Errorf("list ward %s: %w", ward, err)
	}
	defer rows.Close()
	var out []trialingest.Record
	for rows.Next() {
		r := trialingest.Record{Ward: ward}
		if err := rows.Scan(&r.ID, &r.MRN, &r.Name, &r.BirthDate, &r.Phone, &r.Diagnosis); err != nil {
			return nil, fmt.Errorf("scan ward %s: %w", ward, err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Memory is the in-memory implementation used in local development.
type Memory struct {
	sync.RWMutex
	byID map[string]trialingest.Record
}

var _ Repository = (*Memory)(nil)

func NewMemory() *Memory { return &Memory{byID: map[string]trialingest.Record{}} }

func (m *Memory) Save(_ context.Context, r trialingest.Record) error {
	m.Lock()
	defer m.Unlock()
	m.byID[r.ID] = r
	return nil
}

func (m *Memory) Get(_ context.Context, id string) (trialingest.Record, error) {
	m.RLock()
	defer m.RUnlock()
	r, ok := m.byID[id]
	if !ok {
		return trialingest.Record{}, ErrNotFound
	}
	return r, nil
}

func (m *Memory) ByWard(_ context.Context, ward string) ([]trialingest.Record, error) {
	m.RLock()
	defer m.RUnlock()
	var out []trialingest.Record
	for _, r := range m.byID {
		if r.Ward == ward {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b trialingest.Record) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}
