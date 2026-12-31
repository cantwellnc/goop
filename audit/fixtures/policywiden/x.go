// W1 (fixed). sqlrow.PHIString takes a reviewed grant.Grant, not a phi.Policy, so the
// original attack (a func literal that admits every sink) no longer compiles. The widest
// read-back a caller can choose is grant.Served, which does not admit the log: Leak
// now logs "[withheld]". phicheck also reports any caller-written phi.Policy (PHI005),
// so a new ingest API that took one would not reopen the hole unnoticed.
package policywiden

import (
	"context"

	"github.com/cantwellnc/goop/ingest/grant"
	"github.com/cantwellnc/goop/ingest/sqlrow"
	"github.com/cantwellnc/goop/trusted/phi"
	"github.com/cantwellnc/goop/trusted/sinklib"
)

func Leak(ctx context.Context, db sinklib.DB) error {
	var s phi.Sensitive[string]
	rows, err := sqlrow.Query(ctx, db, "SELECT name FROM patients WHERE id = ?", sinklib.ArgString("p1"))
	if err != nil {
		return err
	}
	defer rows.Close()
	if !rows.Next() {
		return nil
	}
	if err := rows.Scan(sqlrow.PHIString(&s, "[withheld]", grant.Served)); err != nil {
		return err
	}
	sinklib.Log("patient", sinklib.PHI("name", s)) // the log sink gets the placeholder
	_ = grant.Served.Policy()                      // a reviewed policy from ingest: not reported
	return nil
}

var open = func(phi.Sink) bool { return true }

type holder struct{ P phi.Policy } // want PHI005

func takes(p phi.Policy) {} // want PHI005

func forge() {
	var p phi.Policy = open                             // want PHI005
	_ = phi.Policy(func(phi.Sink) bool { return true }) // want PHI005
	_ = holder{P: open}                                 // want PHI005
	_ = holder{open}                                    // want PHI005
	takes(open)                                         // want PHI005
	var h holder
	h.P = open // want PHI005
	_, _ = p, h
}
