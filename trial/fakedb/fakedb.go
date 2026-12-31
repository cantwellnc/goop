// Package fakedb is an in-process database/sql driver for the trial. It knows
// just enough SQL shapes for the repository, and rejects a duplicate id the way
// real databases do: by echoing the offending row in the error text.
package fakedb

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"io"
	"strings"
	"sync"
)

type db struct {
	mu   sync.Mutex
	rows []map[string]driver.Value
}

// Open returns a fresh, empty database.
func Open() *sql.DB { return sql.OpenDB(connector{&db{}}) }

var columns = []string{"id", "ward", "mrn", "name", "birth_date", "phone", "diagnosis"}

type connector struct{ d *db }

func (c connector) Connect(context.Context) (driver.Conn, error) { return conn{c.d}, nil }
func (c connector) Driver() driver.Driver                        { return nil }

type conn struct{ d *db }

func (c conn) Prepare(q string) (driver.Stmt, error) { return stmt{c.d, q}, nil }
func (c conn) Close() error                          { return nil }
func (c conn) Begin() (driver.Tx, error)             { return nil, fmt.Errorf("no transactions") }

type stmt struct {
	d *db
	q string
}

func (s stmt) Close() error  { return nil }
func (s stmt) NumInput() int { return -1 }

func (s stmt) Exec(args []driver.Value) (driver.Result, error) {
	s.d.mu.Lock()
	defer s.d.mu.Unlock()
	row := map[string]driver.Value{}
	for i, c := range columns {
		row[c] = args[i]
	}
	for _, r := range s.d.rows {
		if r["id"] == row["id"] {
			return nil, fmt.Errorf("duplicate key violates patients_pkey: failing row contains %v", args)
		}
	}
	s.d.rows = append(s.d.rows, row)
	return driver.RowsAffected(1), nil
}

func (s stmt) Query(args []driver.Value) (driver.Rows, error) {
	s.d.mu.Lock()
	defer s.d.mu.Unlock()
	sel, where, _ := strings.Cut(strings.TrimPrefix(s.q, "SELECT "), " FROM patients WHERE ")
	key, _, _ := strings.Cut(where, " = ")
	out := &rows{cols: strings.Split(sel, ", ")}
	for _, r := range s.d.rows {
		if r[key] != args[0] {
			continue
		}
		var vals []driver.Value
		for _, c := range out.cols {
			vals = append(vals, r[c])
		}
		out.data = append(out.data, vals)
	}
	return out, nil
}

type rows struct {
	cols []string
	data [][]driver.Value
}

func (r *rows) Columns() []string { return r.cols }
func (r *rows) Close() error      { return nil }
func (r *rows) Next(dest []driver.Value) error {
	if len(r.data) == 0 {
		return io.EOF
	}
	copy(dest, r.data[0])
	r.data = r.data[1:]
	return nil
}
