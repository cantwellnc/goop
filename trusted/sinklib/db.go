package sinklib

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/cantwellnc/goop/trusted/phi"
)

// Arg is one bound parameter of a SQL statement: a plain value or a PHI value. Its
// fields are unexported and there is no way to read a value back out of it, so a
// caller can build an argument list and hand it to DB.Exec or DB.QueryRows but never
// hold the raw PHI. The public API deliberately has no `any`.
//
// The zero Arg is invalid; using it makes Exec and QueryRows return an error.
type Arg struct {
	kind argKind
	s    string
	i    int64
	f    float64
	b    bool
	t    time.Time
	phi  phi.Sensitive[string]
}

type argKind uint8

const (
	argInvalid argKind = iota
	argString
	argInt
	argFloat
	argBool
	argTime
	argNull
	argPHI
)

func ArgString(v string) Arg  { return Arg{kind: argString, s: v} }
func ArgInt(v int64) Arg      { return Arg{kind: argInt, i: v} }
func ArgFloat(v float64) Arg  { return Arg{kind: argFloat, f: v} }
func ArgBool(v bool) Arg      { return Arg{kind: argBool, b: v} }
func ArgTime(v time.Time) Arg { return Arg{kind: argTime, t: v} }
func ArgNull() Arg            { return Arg{kind: argNull} }

// ArgPHI binds a Sensitive string. It is written only if the value's policy admits
// phi.SinkDatabase; otherwise the statement is not run and an error is returned.
func ArgPHI(s phi.Sensitive[string]) Arg { return Arg{kind: argPHI, phi: s} }

// Redaction for fmt, slog and JSON. fmt cannot call methods on an unexported
// struct field, so without this a %v of an Arg would print the guts of its Sensitive.
func (Arg) String() string               { return "[ARG]" }
func (Arg) GoString() string             { return "[ARG]" }
func (Arg) Format(f fmt.State, _ rune)   { f.Write([]byte("[ARG]")) }
func (Arg) MarshalJSON() ([]byte, error) { return []byte(`"[ARG]"`), nil }
func (Arg) LogValue() slog.Value         { return slog.StringValue("[ARG]") }

// DeniedError reports an argument whose policy does not admit the database sink.
// It names the position and the sink, never the value.
type DeniedError struct {
	Index int    // zero-based position in the argument list
	Sink  string // plain text: a phi.* type here would make the checker treat the error as PHI-bearing
}

func (e *DeniedError) Error() string {
	return fmt.Sprintf("sinklib: argument %d is not admitted for sink %q; nothing was written", e.Index, e.Sink)
}

// DBError is a database failure with the driver's message removed. A driver may
// quote the failing row in its error (the trial's fake driver did), so when any
// argument is PHI the original error is dropped, not wrapped. Only well-known
// sentinels survive, so errors.Is(err, context.Canceled) and the like still work.
type DBError struct {
	Op   string // "exec", "query", "scan", "iterate" or "close"
	kind error  // a preserved sentinel, or nil
}

func (e *DBError) Error() string {
	if e.kind != nil {
		return "sinklib: database " + e.Op + " failed: " + e.kind.Error()
	}
	return "sinklib: database " + e.Op + " failed (driver detail withheld)"
}
func (e *DBError) Unwrap() error { return e.kind }

var sentinels = []error{
	context.Canceled, context.DeadlineExceeded,
	sql.ErrConnDone, sql.ErrTxDone, driver.ErrBadConn,
}

func sanitize(op string, err error) error {
	if err == nil {
		return nil
	}
	var kind error
	for _, s := range sentinels {
		if errors.Is(err, s) {
			kind = s
			break
		}
	}
	return &DBError{Op: op, kind: kind}
}

// DB is where statements run. It is a concrete type with unexported fields, not an
// interface: an interface (even a small one such as ExecContext(ctx, q string,
// args ...any)) lets a caller supply their own implementation, which would receive
// the concretized PHI as plain `any` values. Build one with OnDB, OnTx or OnConn.
type DB struct {
	exec  func(ctx context.Context, q string, args ...any) (sql.Result, error)
	query func(ctx context.Context, q string, args ...any) (*sql.Rows, error)
}

func OnDB(db *sql.DB) DB {
	if db == nil {
		return DB{}
	}
	return DB{db.ExecContext, db.QueryContext}
}

func OnTx(tx *sql.Tx) DB {
	if tx == nil {
		return DB{}
	}
	return DB{tx.ExecContext, tx.QueryContext}
}

func OnConn(c *sql.Conn) DB {
	if c == nil {
		return DB{}
	}
	return DB{c.ExecContext, c.QueryContext}
}

// bind resolves every argument before anything runs. If any PHI argument is not
// admitted, it returns a *DeniedError and the caller must not touch the database.
// hasPHI tells the caller whether driver errors need to be withheld.
func bind(args []Arg) (vals []any, hasPHI bool, err error) {
	vals = make([]any, len(args))
	for i, a := range args {
		switch a.kind {
		case argString:
			vals[i] = a.s
		case argInt:
			vals[i] = a.i
		case argFloat:
			vals[i] = a.f
		case argBool:
			vals[i] = a.b
		case argTime:
			vals[i] = a.t
		case argNull:
			vals[i] = nil
		case argPHI:
			hasPHI = true
			// Ask before and after the read: a policy that changes its answer between
			// the two (a bug, policies must be pure) must not leave the default
			// placeholder in a database column.
			if !phi.Admits(a.phi, phi.SinkDatabase) {
				return nil, hasPHI, &DeniedError{Index: i, Sink: string(phi.SinkDatabase)}
			}
			v := phi.Concretize(a.phi, phi.SinkDatabase)
			if !phi.Admits(a.phi, phi.SinkDatabase) {
				return nil, hasPHI, &DeniedError{Index: i, Sink: string(phi.SinkDatabase)}
			}
			vals[i] = v
		default:
			return nil, hasPHI, fmt.Errorf("sinklib: argument %d is the zero Arg", i)
		}
	}
	return vals, hasPHI, nil
}

// Exec runs a statement that returns no rows. Write the SQL text as a constant with
// placeholders; PHI goes only through ArgPHI.
func (d DB) Exec(ctx context.Context, query string, args ...Arg) (sql.Result, error) {
	if d.exec == nil {
		return nil, errors.New("sinklib: zero DB; build one with OnDB, OnTx or OnConn")
	}
	vals, hasPHI, err := bind(args)
	if err != nil {
		return nil, err
	}
	res, err := d.exec(ctx, query, vals...)
	if err != nil && hasPHI {
		return nil, sanitize("exec", err)
	}
	return res, err
}

// QueryRows runs a statement that returns rows. It exists for ingestion adapters:
// reading a PHI column goes through ingest/sqlrow, which mints a Sensitive value
// there. phicheck reports QueryRows and Rows.Scan outside ingest and trusted
// packages (PHI007), because a caller holding the rows can scan any column into a
// plain string and the checker cannot tell which columns hold PHI.
//
// The result is a *Rows, not *sql.Rows: every error it returns has the driver's
// text removed, since a driver may quote the bound arguments or the row in it.
func (d DB) QueryRows(ctx context.Context, query string, args ...Arg) (*Rows, error) {
	if d.query == nil {
		return nil, errors.New("sinklib: zero DB; build one with OnDB, OnTx or OnConn")
	}
	vals, hasPHI, err := bind(args)
	if err != nil {
		return nil, err
	}
	rows, err := d.query(ctx, query, vals...)
	if err != nil {
		if hasPHI {
			return nil, sanitize("query", err)
		}
		return nil, err
	}
	return &Rows{r: rows}, nil
}

// Rows is the result of QueryRows. Unlike *sql.Rows its errors never carry driver
// text: Next, Scan, Err and Close failures are *DBError values that keep only
// well-known sentinels such as context.Canceled.
type Rows struct{ r *sql.Rows }

func (r *Rows) Next() bool { return r.r.Next() }

// Scan copies the current row into plain destinations. Only ingestion code may
// call it (PHI007): the destinations are plain Go values.
func (r *Rows) Scan(dest ...any) error { return sanitize("scan", r.r.Scan(dest...)) }

func (r *Rows) Err() error   { return sanitize("iterate", r.r.Err()) }
func (r *Rows) Close() error { return sanitize("close", r.r.Close()) }
