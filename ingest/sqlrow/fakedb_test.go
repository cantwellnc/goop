package sqlrow_test

// A fake database/sql driver, in memory, written for these tests. It is
// deliberately hostile: on certain rows it returns errors that quote the row, the
// way a real driver or database can ("duplicate key value (...)"). All data is synthetic.

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"io"
	"strings"
	"sync"
)

type fakeDB struct {
	mu    sync.Mutex
	rows  [][]string // id, ward, name, phone
	stmts int        // statements that reached the driver
	seen  []string   // every query text that reached the driver
}

func (f *fakeDB) open() *sql.DB { return sql.OpenDB(f) }

func (f *fakeDB) Connect(context.Context) (driver.Conn, error) { return &fakeConn{f}, nil }
func (f *fakeDB) Driver() driver.Driver                        { return f }
func (f *fakeDB) Open(string) (driver.Conn, error)             { return &fakeConn{f}, nil }

type fakeConn struct{ db *fakeDB }

func (c *fakeConn) Prepare(string) (driver.Stmt, error) { return nil, fmt.Errorf("fakedb: no prepare") }
func (c *fakeConn) Close() error                        { return nil }
func (c *fakeConn) Begin() (driver.Tx, error)           { return nil, fmt.Errorf("fakedb: no tx") }

func strs(args []driver.NamedValue) []string {
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = fmt.Sprint(a.Value)
	}
	return out
}

func (c *fakeConn) ExecContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Result, error) {
	c.db.mu.Lock()
	defer c.db.mu.Unlock()
	c.db.stmts++
	c.db.seen = append(c.db.seen, q)
	row := strs(args)
	// Failure modes keyed on the (synthetic) name column.
	switch row[2] {
	case "Failing Person":
		return nil, fmt.Errorf("fakedb: constraint violated by row %v", row)
	case "Cancel Person":
		return nil, fmt.Errorf("fakedb: row %v: %w", row, context.Canceled)
	}
	c.db.rows = append(c.db.rows, row)
	return driver.RowsAffected(1), nil
}

func (c *fakeConn) QueryContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Rows, error) {
	c.db.mu.Lock()
	defer c.db.mu.Unlock()
	c.db.stmts++
	c.db.seen = append(c.db.seen, q)
	key := strs(args)[0]
	col, cols := 0, []string{"id", "ward", "name", "phone"}
	if strings.Contains(q, "WHERE phone") {
		col, cols = 3, []string{"id"}
	}
	r := &fakeRows{cols: cols}
	for _, row := range c.db.rows {
		if row[col] == key {
			if len(cols) == 1 {
				r.data = append(r.data, []string{row[0]})
			} else {
				r.data = append(r.data, row)
			}
		}
	}
	if key == "ECHO-NEXT" { // iteration fails and the error quotes a row
		r.data = [][]string{{"ECHO-NEXT", "ICU", "Echoed Person", "555-0100"}}
		r.failNext = true
	}
	return r, nil
}

type fakeRows struct {
	cols     []string
	data     [][]string
	i        int
	failNext bool
}

func (r *fakeRows) Columns() []string { return r.cols }
func (r *fakeRows) Close() error      { return nil }
func (r *fakeRows) Next(dest []driver.Value) error {
	if r.failNext {
		return fmt.Errorf("fakedb: cursor broke at row %v", r.data[0])
	}
	if r.i >= len(r.data) {
		return io.EOF
	}
	for j, v := range r.data[r.i] {
		dest[j] = v
	}
	r.i++
	return nil
}
