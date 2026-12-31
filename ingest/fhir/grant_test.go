package fhir

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cantwellnc/goop/ingest/grant"
	"github.com/cantwellnc/goop/trusted/phi"
	"github.com/cantwellnc/goop/trusted/sinklib"
)

// sinkDriver accepts every statement and counts the ones that ran, so a test can
// tell a PHI argument the database sink admitted from one it refused.
type sinkDriver struct{ execs *int }

func (d sinkDriver) Open(string) (driver.Conn, error)             { return d, nil }
func (d sinkDriver) Connect(context.Context) (driver.Conn, error) { return d, nil }
func (d sinkDriver) Driver() driver.Driver                        { return d }
func (d sinkDriver) Prepare(string) (driver.Stmt, error)          { return sinkStmt(d), nil }
func (d sinkDriver) Close() error                                 { return nil }
func (d sinkDriver) Begin() (driver.Tx, error)                    { return nil, errors.New("no tx") }

type sinkStmt sinkDriver

func (s sinkStmt) Close() error  { return nil }
func (s sinkStmt) NumInput() int { return -1 }
func (s sinkStmt) Exec([]driver.Value) (driver.Result, error) {
	*s.execs++
	return driver.RowsAffected(1), nil
}
func (s sinkStmt) Query([]driver.Value) (driver.Rows, error) { return nil, io.EOF }

// admitted reports, through the real sinks, which of database, api-response,
// clinician-ui and log receive the real value of s.
func admitted(t *testing.T, s phi.Sensitive[string]) map[phi.Sink]bool {
	t.Helper()
	n := 0
	db := sinklib.OnDB(sql.OpenDB(sinkDriver{&n}))
	_, err := db.Exec(context.Background(), "INSERT", sinklib.ArgPHI(s))
	var den *sinklib.DeniedError
	if err != nil && !errors.As(err, &den) {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	wh, err := sinklib.WriteJSON(rec, 200, sinklib.JSONPHI("v", s))
	if err != nil {
		t.Fatal(err)
	}
	shown := shownToClinician(func() { sinklib.Clinician("v", s) })
	logged := capture(t, func() { sinklib.Log("x", sinklib.PHI("v", s)) })
	return map[phi.Sink]bool{
		phi.SinkDatabase:    n == 1,
		phi.SinkAPIResponse: wh.Err() == nil,
		phi.SinkClinicianUI: !strings.Contains(shown, withheld),
		phi.SinkLog:         !strings.Contains(logged, withheld),
	}
}

// Every populated PHI field is sealed under the read's grant and nothing wider;
// the zero Options mean grant.ClinicianOnly. No grant admits the log.
func TestGrantPerOption(t *testing.T) {
	cases := []struct {
		g    grant.Grant
		want []phi.Sink
	}{
		{0, []phi.Sink{phi.SinkClinicianUI}},
		{grant.ClinicianOnly, []phi.Sink{phi.SinkClinicianUI}},
		{grant.Stored, []phi.Sink{phi.SinkClinicianUI, phi.SinkDatabase}},
		{grant.Served, []phi.Sink{phi.SinkClinicianUI, phi.SinkDatabase, phi.SinkAPIResponse}},
	}
	for _, c := range cases {
		t.Run(c.g.String(), func(t *testing.T) {
			p, err := Read(strings.NewReader(goodDoc), Options{Grant: c.g})
			if err != nil {
				t.Fatal(err)
			}
			fields := phiFields(p)
			if len(fields) != 13 {
				t.Fatalf("expected 13 populated PHI fields, got %d", len(fields))
			}
			want := map[phi.Sink]bool{}
			for _, s := range c.want {
				want[s] = true
			}
			for name, s := range fields {
				for sink, got := range admitted(t, s) {
					if got != want[sink] {
						t.Errorf("%s: sink %s admitted=%v, want %v", name, sink, got, want[sink])
					}
				}
			}
		})
	}
}

func TestUnknownGrantFailsTheRead(t *testing.T) {
	_, err := Read(strings.NewReader(goodDoc), Options{Grant: grant.Grant(99)})
	var e *Error
	if !errors.As(err, &e) || e.Reason != ReasonOption {
		t.Fatalf("want ReasonOption, got %v", err)
	}
}
