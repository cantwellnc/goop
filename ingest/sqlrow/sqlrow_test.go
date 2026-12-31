package sqlrow_test

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cantwellnc/goop/ingest/grant"
	"github.com/cantwellnc/goop/ingest/sqlrow"
	"github.com/cantwellnc/goop/ingest/sqlrow/example"
	"github.com/cantwellnc/goop/trusted/phi"
	"github.com/cantwellnc/goop/trusted/sinklib"
)

// Synthetic values. They are unmistakable so a substring check cannot pass by luck.
const (
	name  = "Zyx Synthetic-Name"
	phone = "555-0142-SYN"
)

func newRepo(t *testing.T) (*example.Repository, *fakeDB) {
	t.Helper()
	f := &fakeDB{}
	db := f.open()
	t.Cleanup(func() { db.Close() })
	return example.NewRepository(db), f
}

func noLeak(t *testing.T, err error, secrets ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("expected an error")
	}
	for e := err; e != nil; e = errors.Unwrap(e) {
		for _, s := range secrets {
			if strings.Contains(e.Error(), s) {
				t.Fatalf("error %T contains a protected value: %q", e, e.Error())
			}
		}
	}
}

// Write, read back, write the read-back value under a second id: the driver must
// hold identical data twice. The test never reads a value itself: it cannot (the
// checker bans it), it can only watch what reaches the driver.
func TestRoundTrip(t *testing.T) {
	ctx := context.Background()
	repo, f := newRepo(t)
	if err := repo.Save(ctx, example.NewPatient("p1", "ICU", name, phone)); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Get(ctx, "p1")
	if err != nil {
		t.Fatal(err)
	}
	got.ID = "p2"
	if err := repo.Save(ctx, got); err != nil {
		t.Fatal(err)
	}
	a, b := f.rows[0], f.rows[1]
	if a[0] != "p1" || a[1] != "ICU" || a[2] != name || a[3] != phone {
		t.Fatalf("driver stored %v", a)
	}
	if b[1] != a[1] || b[2] != a[2] || b[3] != a[3] || b[0] != "p2" {
		t.Fatalf("read-back differs from what was written: %v vs %v", a, b)
	}
	// Lookup by a Sensitive argument.
	id, err := repo.FindByPhone(ctx, example.NewPatient("x", "x", "x", phone).Phone)
	if err != nil || (id != "p1" && id != "p2") {
		t.Fatalf("FindByPhone = %q, %v", id, err)
	}
	if _, err := repo.Get(ctx, "nobody"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("missing row: %v", err)
	}
}

// A value minted with another sink's policy is not written, and not partly written.
func TestPolicyDenialWritesNothing(t *testing.T) {
	ctx := context.Background()
	_, f := newRepo(t)
	db := sinklib.OnDB(f.open())
	uiOnly := phi.New(name, "[withheld]", phi.AllowOnly(phi.SinkClinicianUI))
	logOnly := phi.New(name, "[withheld]", phi.AllowOnly(phi.SinkLog))
	var zero phi.Sensitive[string]
	for label, v := range map[string]phi.Sensitive[string]{"ui only": uiOnly, "log only": logOnly, "zero value": zero} {
		_, err := db.Exec(ctx, `INSERT INTO patients (id, ward, name, phone) VALUES (?, ?, ?, ?)`,
			sinklib.ArgString("p9"), sinklib.ArgString("ICU"), sinklib.ArgPHI(v), sinklib.ArgPHI(v))
		var den *sinklib.DeniedError
		if !errors.As(err, &den) || den.Index != 2 || den.Sink != string(phi.SinkDatabase) {
			t.Fatalf("%s: err = %v", label, err)
		}
		noLeak(t, err, name, "[withheld]")
	}
	if f.stmts != 0 || len(f.rows) != 0 {
		t.Fatalf("driver saw %d statements and %d rows after denials", f.stmts, len(f.rows))
	}
}

// A policy that answers differently the second time must not store the default.
func TestFlappingPolicyStoresNothing(t *testing.T) {
	_, f := newRepo(t)
	var calls atomic.Int32
	flaky := phi.New(name, "[withheld]", func(s phi.Sink) bool { return calls.Add(1) == 1 })
	_, err := sinklib.OnDB(f.open()).Exec(context.Background(), `INSERT`, sinklib.ArgPHI(flaky))
	var den *sinklib.DeniedError
	if !errors.As(err, &den) || f.stmts != 0 {
		t.Fatalf("err = %v, statements = %d", err, f.stmts)
	}
}

// The driver quotes the failing row; the caller must not get it.
func TestDriverErrorEchoIsWithheld(t *testing.T) {
	ctx := context.Background()
	repo, f := newRepo(t)
	err := repo.Save(ctx, example.NewPatient("p3", "ICU", "Failing Person", phone))
	noLeak(t, err, "Failing Person", phone, "p3", "ICU")
	var de *sinklib.DBError
	if !errors.As(err, &de) {
		t.Fatalf("not a *sinklib.DBError: %T", err)
	}
	if f.stmts != 1 {
		t.Fatalf("driver should have been reached once, got %d", f.stmts)
	}
	// A sentinel the driver wrapped around the row survives, the row does not.
	err = repo.Save(ctx, example.NewPatient("p4", "ICU", "Cancel Person", phone))
	noLeak(t, err, "Cancel Person", phone)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("context.Canceled was not preserved: %v", err)
	}
}

// Failures while reading: iteration errors that quote a row, and database/sql's
// own scan errors that quote the value being converted.
func TestReadErrorsAreWithheld(t *testing.T) {
	ctx := context.Background()
	repo, f := newRepo(t)
	if err := repo.Save(ctx, example.NewPatient("p5", "ICU", name, phone)); err != nil {
		t.Fatal(err)
	}
	// Iteration error that echoes the row.
	_, err := repo.Get(ctx, "ECHO-NEXT")
	noLeak(t, err, "Echoed Person", "555-0100", "ECHO-NEXT")
	var re *sqlrow.Error
	if !errors.As(err, &re) {
		t.Fatalf("not a *sqlrow.Error: %v", err)
	}

	// Scan conversion error: the name column scanned as an integer. Sanity first:
	// plain database/sql quotes the value, which is why the wrapper must not.
	plain, err := f.open().Query(`SELECT id, ward, name, phone FROM patients WHERE id = ?`, "p5")
	if err != nil {
		t.Fatal(err)
	}
	var i int64
	plain.Next()
	var s string
	rawErr := plain.Scan(&s, &s, &i, &s)
	plain.Close()
	if rawErr == nil || !strings.Contains(rawErr.Error(), name) {
		t.Fatalf("premise: plain database/sql should quote the value, got %v", rawErr)
	}
	rows, err := sqlrow.Query(ctx, sinklib.OnDB(f.open()), `SELECT id, ward, name, phone FROM patients WHERE id = ?`, sinklib.ArgString("p5"))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	rows.Next()
	var id, ward, ph string
	var n int64
	err = rows.Scan(sqlrow.String(&id), sqlrow.String(&ward), sqlrow.Int(&n), sqlrow.String(&ph))
	noLeak(t, err, name, phone)
	if id != "" || ward != "" || ph != "" {
		t.Fatalf("a failed Scan must not assign any destination: %q %q %q", id, ward, ph)
	}
}

func TestPHIStringNeedsPolicy(t *testing.T) {
	_, f := newRepo(t)
	db := sinklib.OnDB(f.open())
	rows, err := sqlrow.Query(context.Background(), db, `SELECT id FROM patients WHERE id = ?`, sinklib.ArgString("x"))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var s phi.Sensitive[string]
	if err := rows.Scan(sqlrow.PHIString(&s, "[withheld]", 0)); err == nil {
		t.Fatal("the zero grant must be rejected")
	}
	if err := rows.Scan(sqlrow.PHIString(&s, "[withheld]", grant.Grant(200))); err == nil {
		t.Fatal("an unreviewed grant number must be rejected")
	}
	if err := rows.Scan(sqlrow.PHIString(nil, "[withheld]", grant.ClinicianOnly)); err == nil {
		t.Fatal("nil destination must be rejected")
	}
	if err := rows.Scan(sqlrow.Col{}); err == nil {
		t.Fatal("zero Col must be rejected")
	}
}

// A scanned value carries the grant the caller named at the boundary: one that
// does not admit the database is refused when written back.
func TestScannedPolicyIsEnforcedOnWriteBack(t *testing.T) {
	ctx := context.Background()
	repo, f := newRepo(t)
	if err := repo.Save(ctx, example.NewPatient("p6", "ICU", name, phone)); err != nil {
		t.Fatal(err)
	}
	db := sinklib.OnDB(f.open())
	rows, err := sqlrow.Query(ctx, db, `SELECT id, ward, name, phone FROM patients WHERE id = ?`, sinklib.ArgString("p6"))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	rows.Next()
	var id, ward string
	var nm phi.Sensitive[string]
	if err := rows.Scan(sqlrow.String(&id), sqlrow.String(&ward),
		sqlrow.PHIString(&nm, "[withheld]", grant.ClinicianOnly), sqlrow.String(&ward)); err != nil {
		t.Fatal(err)
	}
	before := f.stmts
	_, err = db.Exec(ctx, `INSERT`, sinklib.ArgPHI(nm))
	var den *sinklib.DeniedError
	if !errors.As(err, &den) || f.stmts != before {
		t.Fatalf("err = %v, statements %d -> %d", err, before, f.stmts)
	}
}

// DOCUMENTED LIMIT, asserted so it cannot change silently: the API cannot know which
// columns hold PHI. A caller who scans the name column with sqlrow.String gets the
// raw text. The checker cannot see this either (it is a plain string). Review rule:
// every column that holds PHI is scanned with PHIString; see docs/10-database-sink.md.
func TestLimitPlainScanOfPHIColumnIsNotPrevented(t *testing.T) {
	ctx := context.Background()
	repo, f := newRepo(t)
	if err := repo.Save(ctx, example.NewPatient("p7", "ICU", name, phone)); err != nil {
		t.Fatal(err)
	}
	rows, err := sqlrow.Query(ctx, sinklib.OnDB(f.open()), `SELECT id, ward, name, phone FROM patients WHERE id = ?`, sinklib.ArgString("p7"))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	rows.Next()
	var id, ward, nm, ph string
	if err := rows.Scan(sqlrow.String(&id), sqlrow.String(&ward), sqlrow.String(&nm), sqlrow.String(&ph)); err != nil {
		t.Fatal(err)
	}
	if nm != name {
		t.Fatalf("limit changed: plain scan returned %q", nm)
	}
}
