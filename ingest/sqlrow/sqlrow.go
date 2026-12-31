// Package sqlrow is the read side of the database sink: it scans SQL columns into
// phi.Sensitive values. Minting a Sensitive needs phi.New, which only ingestion code
// may call, so this package lives under ingest/ and the caller names a reviewed
// grant (ingest/grant) at the boundary. The raw column text goes from the driver into a local variable
// here and straight into phi.New; no function in this package returns it.
//
// Errors never carry column values. database/sql's own scan errors can quote the
// value ("converting driver.Value type string ("...") to a int64"), and a driver may
// quote a whole row, so every error from Next, Scan and Err is replaced by one
// that has only a position and, where possible, a context sentinel.
package sqlrow

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"

	"github.com/cantwellnc/goop/ingest/grant"
	"github.com/cantwellnc/goop/trusted/phi"
	"github.com/cantwellnc/goop/trusted/sinklib"
)

// Error is a database read failure with the driver's text removed.
type Error struct {
	Op     string // "query", "scan", "iterate"
	Column int    // zero-based, or -1 when not about one column
	kind   error  // preserved sentinel such as context.Canceled, or nil
}

func (e *Error) Error() string {
	s := "sqlrow: " + e.Op + " failed"
	if e.Column >= 0 {
		s += fmt.Sprintf(" at column %d", e.Column)
	}
	s += " (driver detail withheld)"
	if e.kind != nil {
		s += ": " + e.kind.Error()
	}
	return s
}
func (e *Error) Unwrap() error { return e.kind }

var sentinels = []error{context.Canceled, context.DeadlineExceeded, sql.ErrConnDone, sql.ErrTxDone, driver.ErrBadConn}

func fail(op string, col int, err error) error {
	var kind error
	for _, s := range sentinels {
		if errors.Is(err, s) {
			kind = s
			break
		}
	}
	return &Error{Op: op, Column: col, kind: kind}
}

// Col says how to scan one result column. Build it with String, Int or PHIString.
type Col struct {
	dest   func() any // pointer handed to database/sql: always a plain Go pointer
	commit func()     // runs only after the whole row scanned without error
	reset  func()     // runs after a failed scan: drops any partly scanned text
	err    error      // construction error, reported by Scan
}

// String scans a plain, non-PHI text column.
func String(dst *string) Col {
	if dst == nil {
		return Col{err: errors.New("sqlrow: String needs a destination")}
	}
	var tmp string
	return Col{dest: func() any { return &tmp }, commit: func() { *dst = tmp }, reset: func() { tmp = "" }}
}

// Int scans a plain, non-PHI integer column.
func Int(dst *int64) Col {
	if dst == nil {
		return Col{err: errors.New("sqlrow: Int needs a destination")}
	}
	var tmp int64
	return Col{dest: func() any { return &tmp }, commit: func() { *dst = tmp }, reset: func() { tmp = 0 }}
}

// PHIString scans a text column into a Sensitive value sealed under a reviewed
// grant (ingest/grant), which decides which sinks (clinician UI, database, API
// response) may later see the real value; every other sink sees the placeholder.
// It takes a Grant, not a phi.Policy: a caller-written policy could widen a value
// on its way back from the database (audit finding W1). An invalid grant is
// rejected rather than minting a value nobody can ever read. A NULL column is an
// error.
//
// The database does not store the grant the value was written under, so the
// reader still chooses which reviewed grant to read it back with. Use the grant
// the writer used; the widest a mistake can reach is grant.Served.
func PHIString(dst *phi.Sensitive[string], placeholder string, g grant.Grant) Col {
	if dst == nil || !g.Valid() {
		return Col{err: errors.New("sqlrow: PHIString needs a destination and a valid grant")}
	}
	policy := g.Policy()
	var raw string
	return Col{
		dest: func() any { return &raw },
		commit: func() {
			*dst = phi.New(raw, placeholder, policy)
			raw = ""
		},
		reset: func() { raw = "" },
	}
}

// Rows is the result of Query. It does not expose the underlying rows.
type Rows struct{ r *sinklib.Rows }

// Query runs a read through the database sink. Arguments follow the write side's
// rules: PHI arguments must be admitted for phi.SinkDatabase.
func Query(ctx context.Context, db sinklib.DB, query string, args ...sinklib.Arg) (*Rows, error) {
	r, err := db.QueryRows(ctx, query, args...)
	if err != nil {
		return nil, err // already withheld by sinklib when an argument is PHI
	}
	return &Rows{r}, nil
}

func (r *Rows) Next() bool { return r.r.Next() }

// Err reports an iteration failure, without the driver's text.
func (r *Rows) Err() error {
	if err := r.r.Err(); err != nil {
		return fail("iterate", -1, err)
	}
	return nil
}

func (r *Rows) Close() error {
	if err := r.r.Close(); err != nil {
		return fail("iterate", -1, err)
	}
	return nil
}

// Scan reads the current row into the destinations, in column order. Nothing is
// written to any destination unless every column scanned.
func (r *Rows) Scan(cols ...Col) error {
	dests := make([]any, len(cols))
	for i, c := range cols {
		if c.err != nil {
			return c.err
		}
		if c.dest == nil {
			return fmt.Errorf("sqlrow: column %d is the zero Col", i)
		}
		dests[i] = c.dest()
	}
	if err := r.r.Scan(dests...); err != nil {
		for _, c := range cols {
			c.reset()
		}
		return fail("scan", -1, err)
	}
	for _, c := range cols {
		c.commit()
	}
	return nil
}
