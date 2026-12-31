package audit_test

// A minimal in-memory database/sql driver for the audit tests. It is hostile on
// purpose: it can quote its bound arguments in errors, as real drivers do.

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"io"
)

type fdb struct {
	stored      []string // the single "name" column, one entry per Exec
	execErr     func(args []string) error
	nextErr     func(args []string) error // returned by Rows.Next after the first row
	lastQueryAr []string
}

func (f *fdb) open() *sql.DB                                { return sql.OpenDB(f) }
func (f *fdb) Connect(context.Context) (driver.Conn, error) { return &fconn{f}, nil }
func (f *fdb) Driver() driver.Driver                        { return f }
func (f *fdb) Open(string) (driver.Conn, error)             { return &fconn{f}, nil }

type fconn struct{ db *fdb }

func (c *fconn) Prepare(string) (driver.Stmt, error) { return nil, fmt.Errorf("no prepare") }
func (c *fconn) Close() error                        { return nil }
func (c *fconn) Begin() (driver.Tx, error)           { return nil, fmt.Errorf("no tx") }

func strs(a []driver.NamedValue) []string {
	o := make([]string, len(a))
	for i, v := range a {
		o[i] = fmt.Sprint(v.Value)
	}
	return o
}

func (c *fconn) ExecContext(_ context.Context, _ string, a []driver.NamedValue) (driver.Result, error) {
	args := strs(a)
	if c.db.execErr != nil {
		if err := c.db.execErr(args); err != nil {
			return nil, err
		}
	}
	if len(args) > 0 {
		c.db.stored = append(c.db.stored, args[0])
	}
	return driver.RowsAffected(1), nil
}

func (c *fconn) QueryContext(_ context.Context, _ string, a []driver.NamedValue) (driver.Rows, error) {
	c.db.lastQueryAr = strs(a)
	return &frows{db: c.db, args: strs(a)}, nil
}

type frows struct {
	db   *fdb
	args []string
	i    int
}

func (r *frows) Columns() []string { return []string{"name"} }
func (r *frows) Close() error      { return nil }
func (r *frows) Next(dest []driver.Value) error {
	if r.i < len(r.db.stored) {
		dest[0] = r.db.stored[r.i]
		r.i++
		return nil
	}
	if r.db.nextErr != nil && r.i == len(r.db.stored) {
		r.i++
		return r.db.nextErr(r.args)
	}
	return io.EOF
}
