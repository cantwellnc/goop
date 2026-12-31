package sinklib_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/cantwellnc/goop/trusted/phi"
	"github.com/cantwellnc/goop/trusted/sinklib"
)

const secret = "Qrs Synthetic-Secret"

// recorder is a minimal fake driver: it remembers the arguments it was given and
// can fail with an error that quotes them.
type recorder struct {
	calls [][]driver.Value
	fail  bool
}

func (r *recorder) Connect(context.Context) (driver.Conn, error) { return &rconn{r}, nil }
func (r *recorder) Driver() driver.Driver                        { return nil }

type rconn struct{ r *recorder }

func (c *rconn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("no") }
func (c *rconn) Close() error                        { return nil }
func (c *rconn) Begin() (driver.Tx, error)           { return nil, errors.New("no") }
func (c *rconn) ExecContext(_ context.Context, _ string, a []driver.NamedValue) (driver.Result, error) {
	var vs []driver.Value
	for _, v := range a {
		vs = append(vs, v.Value)
	}
	c.r.calls = append(c.r.calls, vs)
	if c.r.fail {
		return nil, fmt.Errorf("driver: bad row %v", vs)
	}
	return driver.RowsAffected(1), nil
}

func TestBindsEveryKind(t *testing.T) {
	r := &recorder{}
	db := sinklib.OnDB(sql.OpenDB(r))
	ts := time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)
	_, err := db.Exec(context.Background(), "x",
		sinklib.ArgString("s"), sinklib.ArgInt(7), sinklib.ArgFloat(1.5), sinklib.ArgBool(true),
		sinklib.ArgTime(ts), sinklib.ArgNull(),
		sinklib.ArgPHI(phi.New(secret, "[withheld]", phi.AllowOnly(phi.SinkDatabase))))
	if err != nil {
		t.Fatal(err)
	}
	got := r.calls[0]
	want := []driver.Value{"s", int64(7), 1.5, true, ts, nil, secret}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("driver got %v, want %v", got, want)
	}
}

func TestDenialIsAllOrNothingAndQuiet(t *testing.T) {
	r := &recorder{}
	db := sinklib.OnDB(sql.OpenDB(r))
	denied := phi.New(secret, "[withheld]", phi.AllowOnly(phi.SinkClinicianUI, phi.SinkLog))
	_, err := db.Exec(context.Background(), "x", sinklib.ArgString("first"), sinklib.ArgPHI(denied))
	var de *sinklib.DeniedError
	if !errors.As(err, &de) || de.Index != 1 {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "[withheld]") {
		t.Fatalf("error text carries the value or its placeholder: %q", err)
	}
	if len(r.calls) != 0 {
		t.Fatalf("driver was called: %v", r.calls)
	}
}

func TestDriverEchoWithheldOnlyWhenPHIBound(t *testing.T) {
	r := &recorder{fail: true}
	db := sinklib.OnDB(sql.OpenDB(r))
	ok := phi.New(secret, "[withheld]", phi.AllowOnly(phi.SinkDatabase))
	_, err := db.Exec(context.Background(), "x", sinklib.ArgPHI(ok))
	var dbe *sinklib.DBError
	if !errors.As(err, &dbe) || strings.Contains(err.Error(), secret) {
		t.Fatalf("err = %v", err)
	}
	// Without a PHI argument there is nothing to protect, and detail is kept.
	_, err = db.Exec(context.Background(), "x", sinklib.ArgString("plain"))
	if err == nil || !strings.Contains(err.Error(), "bad row") {
		t.Fatalf("plain error should keep its detail: %v", err)
	}
}

func TestZeroValuesFailClosed(t *testing.T) {
	if _, err := (sinklib.DB{}).Exec(context.Background(), "x"); err == nil {
		t.Fatal("zero DB must error")
	}
	if _, err := (sinklib.DB{}).QueryRows(context.Background(), "x"); err == nil {
		t.Fatal("zero DB must error")
	}
	if _, err := sinklib.OnDB(nil).Exec(context.Background(), "x"); err == nil {
		t.Fatal("nil *sql.DB must error")
	}
	r := &recorder{}
	if _, err := sinklib.OnDB(sql.OpenDB(r)).Exec(context.Background(), "x", sinklib.Arg{}); err == nil || len(r.calls) != 0 {
		t.Fatalf("zero Arg: err=%v calls=%v", err, r.calls)
	}
}

// An Arg holding PHI must print as a placeholder under every fmt verb. fmt cannot
// call methods on unexported struct fields, so Arg carries the methods itself.
func TestArgPrintsRedacted(t *testing.T) {
	a := sinklib.ArgPHI(phi.New(secret, "[withheld]", phi.AllowOnly(phi.SinkDatabase)))
	out := []string{
		fmt.Sprintf("%v|%+v|%#v|%s|%q|%d|%x", a, a, a, a, a, a, a),
		fmt.Sprint([]sinklib.Arg{a}),
		fmt.Sprintf("%+v", map[string]sinklib.Arg{"k": a}),
	}
	b, _ := json.Marshal(a)
	out = append(out, string(b), slog.AnyValue(a).String())
	for _, s := range out {
		if strings.Contains(s, secret) {
			t.Fatalf("printed the value: %q", s)
		}
	}
}
